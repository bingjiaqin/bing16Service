package studio

import (
	"bing16Service/internal/interface/git"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
	"net/url"
	"os/exec"
	"strings"
	"time"
)

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func parseArticle(b []byte) (Fields, error) {
	var f Fields
	text := strings.ReplaceAll(strings.TrimPrefix(string(b), "\uFEFF"), "\r\n", "\n")
	if strings.HasPrefix(text, "---\n") {
		header, body, ok := strings.Cut(text[4:], "\n---\n")
		if !ok {
			return f, errors.New("invalid header")
		}
		if e := yaml.Unmarshal([]byte(header), &f); e != nil {
			return f, e
		}
		text = body
	}
	f.Content = text
	if f.Date == "" {
		f.Date = time.Now().Format("2006-01-02")
	}
	return f, nil
}
func render(d Draft) ([]byte, error) {
	meta := map[string]any{"title": d.Title, "description": d.Description, "order": d.Order, "date": d.Date}
	if d.Cover != "" {
		u, e := url.Parse(d.Cover)
		if e != nil || !(u.Scheme == "https" && u.Host != "" || strings.HasPrefix(d.Cover, "/") && !strings.HasPrefix(d.Cover, "//")) {
			return nil, errors.New("invalid cover")
		}
		meta["cover"] = d.Cover
	}
	if d.Section == "wyzx" {
		meta["tags"] = d.Tags
	} else {
		meta["group"] = d.Group
	}
	header, e := yaml.Marshal(meta)
	if e != nil {
		return nil, e
	}
	return []byte("---\n" + string(header) + "---\n" + d.Content), nil
}
func (s *Service) edit(c *gin.Context) {
	d := Draft{Fields: Fields{Section: c.Param("section"), Slug: c.Param("slug")}}
	if !section(d.Section) || !validSlug.MatchString(d.Slug) {
		fail(c, 400, "文章路径无效")
		return
	}
	var b []byte
	err := git.WithWriter(func() error {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "git", "fetch", "--quiet", "origin", "main")
		cmd.Dir = s.dir
		if err := cmd.Run(); err != nil {
			return err
		}
		cmd = exec.CommandContext(ctx, "git", "show", "origin/main:"+d.path())
		cmd.Dir = s.dir
		var err error
		b, err = cmd.Output()
		return err
	})
	if err != nil {
		fail(c, 503, "无法从 Git 获取原文，请检查文章地址或稍后重试")
		return
	}
	f, e := parseArticle(b)
	if e != nil {
		fail(c, 422, "无法解析文章元数据")
		return
	}
	f.Section = d.Section
	f.Slug = d.Slug
	s.insert(c, f, digest(b))
}
func (s *Service) history(c *gin.Context) {
	var status, sha string
	err := s.db.QueryRow("SELECT status,sha FROM publish_history WHERE request=?", c.Param("request")).Scan(&status, &sha)
	if !problem(c, err) {
		c.JSON(200, gin.H{"status": status, "commit": sha})
	}
}

func (s *Service) publish(c *gin.Context) {
	var input struct {
		Version int `json:"version"`
	}
	if c.ShouldBindJSON(&input) != nil {
		fail(c, 400, "缺少发布版本")
		return
	}
	d, e := s.read(c.Param("id"))
	if problem(c, e) {
		return
	}
	if d.Version != input.Version {
		fail(c, 409, "草稿已更新，请刷新并核对内容")
		return
	}
	if !d.valid() {
		fail(c, 400, "请检查标题、正文、日期和文章标识")
		return
	}
	output, e := render(d)
	if e != nil {
		fail(c, 400, "封面请使用 HTTPS 或站内路径")
		return
	}
	request := fmt.Sprintf("article-%s-%d", d.ID, d.Version)
	success := func() {
		c.JSON(200, gin.H{"status": "published", "commit": d.Commit, "request": request, "digest": digest(output), "path": strings.TrimPrefix(d.path(), "public/")})
	}
	if d.Status == "published" {
		success()
		return
	}
	tx, e := s.db.Begin()
	if problem(c, e) {
		return
	}
	defer tx.Rollback()
	r, e := tx.Exec("UPDATE drafts SET status='publishing' WHERE id=? AND version=? AND status IN ('draft','failed')", d.ID, d.Version)
	if !changed(c, r, e) {
		return
	}
	_, e = tx.Exec("INSERT OR REPLACE INTO publish_history VALUES(?,?,?,'publishing','',?)", request, d.ID, d.Version, time.Now().UnixMilli())
	if problem(c, e) || problem(c, tx.Commit()) {
		return
	}

	sha, publishErr := git.PublishFile(s.dir, d.path(), request, digest(output), true, func(current []byte) ([]byte, error) {
		if current == nil && d.Source != "" || current != nil && digest(current) != d.Source {
			return nil, git.ErrConflict
		}
		return output, nil
	})
	d.Commit = sha
	status := "published"
	if publishErr != nil {
		status = "failed"
	}
	finish, e := s.db.Begin()
	if problem(c, e) {
		return
	}
	defer finish.Rollback()
	now := time.Now().UnixMilli()
	_, e = finish.Exec("UPDATE drafts SET status=?,sha=?,updated=? WHERE id=? AND version=?", status, sha, now, d.ID, d.Version)
	if problem(c, e) {
		return
	}
	_, e = finish.Exec("UPDATE publish_history SET status=?,sha=?,updated=? WHERE request=?", status, sha, now, request)
	if problem(c, e) || problem(c, finish.Commit()) {
		return
	}
	if errors.Is(publishErr, git.ErrConflict) {
		fail(c, 409, "同名文章已存在或原文已更新。草稿已保留，请核对原文或另存新地址")
		return
	}
	if publishErr != nil {
		fail(c, 503, "提交尚未确认，草稿已保留。请用原草稿重试")
		return
	}
	success()
}
