package studio

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type image struct {
	Key string `json:"key"`
	URL string `json:"url"`
}

func (s *Service) images(c *gin.Context) {
	rows, e := s.db.Query("SELECT id,url FROM draft_images WHERE draft=? ORDER BY created DESC", c.Param("id"))
	if problem(c, e) {
		return
	}
	defer rows.Close()
	out := []image{}
	for rows.Next() {
		var img image
		if problem(c, rows.Scan(&img.Key, &img.URL)) {
			return
		}
		out = append(out, img)
	}
	if !problem(c, rows.Err()) {
		c.JSON(200, out)
	}
}
func (s *Service) upload(c *gin.Context) {
	const limit = 20 << 20
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit+(128<<10))
	if c.Request.ParseMultipartForm(2<<20) != nil {
		fail(c, 400, "单张图片最大 20 MB")
		return
	}
	defer c.Request.MultipartForm.RemoveAll()
	d, e := s.read(c.PostForm("draftId"))
	if problem(c, e) {
		return
	}
	if d.Status != "draft" && d.Status != "failed" {
		fail(c, 409, "草稿不可编辑")
		return
	}
	file, info, e := c.Request.FormFile("file")
	if e != nil {
		fail(c, 400, "请选择图片")
		return
	}
	defer file.Close()
	if info.Size > limit {
		fail(c, 413, "图片超过 20 MB")
		return
	}
	var head [512]byte
	n, _ := io.ReadFull(file, head[:])
	ext := map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/gif": "gif", "image/webp": "webp"}[http.DetectContentType(head[:n])]
	if ext == "" {
		fail(c, 415, "只接受 JPEG、PNG、GIF 和 WebP 图片")
		return
	}
	token, e := os.ReadFile(s.tokenFile)
	if e != nil || len(bytes.TrimSpace(token)) == 0 {
		fail(c, 503, "图床未配置")
		return
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, e := form.CreateFormFile("file", "blog-"+randomID()+"."+ext)
	if e == nil {
		_, e = io.Copy(part, io.MultiReader(bytes.NewReader(head[:n]), file))
	}
	if e != nil || form.Close() != nil {
		fail(c, 400, "无法读取图片")
		return
	}
	req, e := http.NewRequestWithContext(c.Request.Context(), "POST", s.uploadURL, &body)
	if e != nil {
		fail(c, 500, "图床配置错误")
		return
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", form.FormDataContentType())
	client := http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		fail(c, 502, "暂时无法连接图床")
		return
	}
	defer res.Body.Close()
	var reply struct {
		Status bool
		Data   struct {
			Key   string
			Links struct{ URL string }
		}
	}
	if res.StatusCode/100 != 2 || json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&reply) != nil || !reply.Status || reply.Data.Key == "" {
		fail(c, 502, fmt.Sprintf("图床未接受图片，请检查文件大小、格式或令牌 (%d)", res.StatusCode))
		return
	}
	u, e := url.Parse(reply.Data.Links.URL)
	if e != nil || u.Path == "" || !strings.HasPrefix(u.Path, "/") {
		fail(c, 502, "图床未返回有效地址")
		return
	}
	img := image{reply.Data.Key, "https://lsky.remnants.cc:2096" + u.RequestURI()}
	_, e = s.db.Exec("INSERT OR IGNORE INTO draft_images VALUES(?,?,?,?)", img.Key, d.ID, img.URL, time.Now().UnixMilli())
	if !problem(c, e) {
		c.JSON(201, img)
	}
}
