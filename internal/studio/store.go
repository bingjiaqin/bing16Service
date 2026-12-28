package studio

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"bing16Service/internal/middleware"
	"github.com/gin-gonic/gin"
	_ "github.com/mattn/go-sqlite3"
	"github.com/spf13/viper"
)

type Fields struct {
	Section     string   `json:"section"`
	Slug        string   `json:"slug"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Date        string   `json:"date"`
	Tags        []string `json:"tags"`
	Cover       string   `json:"cover"`
	Group       string   `json:"group"`
	Order       int      `json:"order"`
	Content     string   `json:"content"`
}
type Draft struct {
	Fields
	ID      string `json:"id"`
	Version int    `json:"version"`
	Source  string `json:"source"`
	Status  string `json:"status"`
	Updated int64  `json:"updated"`
	Commit  string `json:"commit"`
}
type Service struct {
	db                        *sql.DB
	dir, uploadURL, tokenFile string
}

func Open(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite3", path+"?_busy_timeout=5000&_journal_mode=WAL&_foreign_keys=on")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
 CREATE TABLE IF NOT EXISTS drafts(id TEXT PRIMARY KEY, version INTEGER NOT NULL, fields BLOB NOT NULL, source TEXT NOT NULL, status TEXT NOT NULL, updated INTEGER, sha TEXT DEFAULT '');
 CREATE TABLE IF NOT EXISTS draft_images(id TEXT PRIMARY KEY,draft TEXT REFERENCES drafts(id) ON DELETE CASCADE,url TEXT,created INTEGER);
 CREATE TABLE IF NOT EXISTS publish_history(request TEXT PRIMARY KEY,draft TEXT,version INTEGER,status TEXT,sha TEXT,updated INTEGER);
 UPDATE drafts SET status='failed' WHERE status='publishing';
 UPDATE publish_history SET status='failed' WHERE status='publishing';`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}
func Register(r *gin.Engine, db *sql.DB) {
	s := &Service{db, viper.GetString("project.workspace"), "http://host.docker.internal:16/api/v1/upload", "/run/secrets/lsky_token"}
	s.register(r, middleware.StudioAuth())
}
func (s *Service) register(r *gin.Engine, auth gin.HandlerFunc) {
	g := r.Group("/blog", auth)
	g.GET("/admin/me", func(c *gin.Context) { c.JSON(200, gin.H{"admin": true}) })
	g.GET("/drafts", s.list)
	g.POST("/drafts", s.create)
	g.GET("/drafts/:id", s.get)
	g.PUT("/drafts/:id", s.save)
	g.DELETE("/drafts/:id", s.remove)
	g.POST("/drafts/:id/publish", s.publish)
	g.GET("/drafts/:id/images", s.images)
	g.POST("/images/upload", s.upload)
	g.POST("/articles/:section/:slug/edit", s.edit)
	g.GET("/publishes/:request", s.history)
	for _, p := range []string{"/admin/me", "/drafts", "/drafts/:id", "/drafts/:id/publish", "/drafts/:id/images", "/images/upload", "/articles/:section/:slug/edit", "/publishes/:request"} {
		r.OPTIONS("/blog"+p, func(c *gin.Context) { c.Status(204) })
	}
}
func fail(c *gin.Context, code int, msg string) { c.AbortWithStatusJSON(code, gin.H{"message": msg}) }
func problem(c *gin.Context, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, sql.ErrNoRows) {
		fail(c, 404, "草稿或发布记录不存在")
	} else {
		fail(c, 500, "草稿库操作失败")
	}
	return true
}
func randomID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return fmt.Sprintf("%x", b)
}

var validSlug = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,99}$`)

func section(v string) bool { return v == "wyzx" || v == "fgly" }
func bind(c *gin.Context, d *Draft) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 3<<20)
	if c.ShouldBindJSON(d) != nil || !section(d.Section) || len(d.Content) > 2<<20 || len(d.Title) > 1024 || len(d.Slug) > 400 {
		fail(c, 400, "请检查栏目和正文大小（上限 2 MB）")
		return false
	}
	return true
}

const selectDraft = "SELECT id,version,fields,source,status,updated,sha FROM drafts"

func scan(row interface{ Scan(...any) error }) (Draft, error) {
	var d Draft
	var b []byte
	err := row.Scan(&d.ID, &d.Version, &b, &d.Source, &d.Status, &d.Updated, &d.Commit)
	if err == nil {
		err = json.Unmarshal(b, &d.Fields)
	}
	return d, err
}
func (s *Service) read(id string) (Draft, error) {
	return scan(s.db.QueryRow(selectDraft+" WHERE id=?", id))
}
func (s *Service) get(c *gin.Context) {
	d, e := s.read(c.Param("id"))
	if !problem(c, e) {
		c.JSON(200, d)
	}
}
func (s *Service) list(c *gin.Context) {
	rows, e := s.db.Query(selectDraft + " WHERE status!='published' ORDER BY updated DESC")
	if problem(c, e) {
		return
	}
	defer rows.Close()
	items := []Draft{}
	for rows.Next() {
		d, e := scan(rows)
		if problem(c, e) {
			return
		}
		d.Content = ""
		items = append(items, d)
	}
	if !problem(c, rows.Err()) {
		c.JSON(200, items)
	}
}
func (s *Service) insert(c *gin.Context, f Fields, source string) {
	d := Draft{Fields: f, ID: randomID(), Version: 1, Source: source, Status: "draft", Updated: time.Now().UnixMilli()}
	if d.Slug == "" {
		d.Slug = time.Now().Format("20060102") + "-" + d.ID[:8]
	}
	b, _ := json.Marshal(d.Fields)
	_, err := s.db.Exec("INSERT INTO drafts(id,version,fields,source,status,updated) VALUES(?,1,?,?,'draft',?)", d.ID, b, source, d.Updated)
	if !problem(c, err) {
		c.JSON(201, d)
	}
}
func (s *Service) create(c *gin.Context) {
	var d Draft
	if bind(c, &d) {
		s.insert(c, d.Fields, "")
	}
}
func changed(c *gin.Context, r sql.Result, e error) bool {
	if problem(c, e) {
		return false
	}
	if n, _ := r.RowsAffected(); n != 1 {
		fail(c, 409, "草稿版本已变化，请对比后另存或重新加载")
		return false
	}
	return true
}
func (s *Service) save(c *gin.Context) {
	var d Draft
	if !bind(c, &d) {
		return
	}
	old, e := s.read(c.Param("id"))
	if problem(c, e) {
		return
	}
	if d.Section != old.Section || (old.Source != "" && d.Slug != old.Slug) {
		fail(c, 400, "不能修改原文路径")
		return
	}
	b, _ := json.Marshal(d.Fields)
	now := time.Now().UnixMilli()
	r, e := s.db.Exec("UPDATE drafts SET fields=?,updated=?,version=version+1,status='draft' WHERE id=? AND version=? AND status IN ('draft','failed')", b, now, old.ID, d.Version)
	if changed(c, r, e) {
		old.Fields = d.Fields
		old.Updated = now
		old.Version++
		old.Status = "draft"
		c.JSON(200, old)
	}
}
func (s *Service) remove(c *gin.Context) {
	r, e := s.db.Exec("DELETE FROM drafts WHERE id=? AND version=? AND status IN ('draft','failed')", c.Param("id"), c.Query("version"))
	if changed(c, r, e) {
		c.Status(204)
	}
}
func (d Draft) path() string { return "public/article/" + d.Section + "/" + d.Slug + ".md" }
func (d Draft) valid() bool {
	_, err := time.Parse("2006-01-02", d.Date)
	return err == nil && validSlug.MatchString(d.Slug) && strings.TrimSpace(d.Title) != "" && strings.TrimSpace(d.Content) != "" && section(d.Section)
}
