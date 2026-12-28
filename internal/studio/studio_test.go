package studio

import (
	"bing16Service/internal/middleware"
	"bytes"
	"encoding/json"
	"github.com/gin-gonic/gin"
	im "image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testService(t *testing.T) (*Service, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	root := t.TempDir()
	db, e := Open(filepath.Join(root, "blog.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	s := &Service{db: db, dir: root}
	r := gin.New()
	r.Use(middleware.BlogCORS())
	s.register(r, func(c *gin.Context) { c.Next() })
	return s, r
}
func call(t *testing.T, r http.Handler, method, path string, data any, want int) []byte {
	t.Helper()
	b, _ := json.Marshal(data)
	req := httptest.NewRequest(method, "/blog/"+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != want {
		t.Fatalf("%s %s: got %d want %d %s", method, path, w.Code, want, w.Body.String())
	}
	return w.Body.Bytes()
}
func TestPrivate(t *testing.T) {
	s, _ := testService(t)
	r := gin.New()
	r.Use(middleware.BlogCORS())
	s.register(r, middleware.StudioAuth())
	call(t, r, "GET", "drafts", nil, 401)
	call(t, r, "POST", "images/upload", nil, 401)
	call(t, r, "PUT", "drafts/x", nil, 401)
	call(t, r, "OPTIONS", "drafts/x", nil, 204)
}
func TestEditor(t *testing.T) {
	s, r := testService(t)
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = s.dir
		b, e := cmd.CombinedOutput()
		if e != nil {
			t.Fatal(string(b))
		}
		return strings.TrimSpace(string(b))
	}
	git("init", "--bare", "-b", "main", "origin.git")
	git("init", "-b", "main")
	git("remote", "add", "origin", "./origin.git")
	git("config", "user.email", "test@example.invalid")
	git("config", "user.name", "test")
	git("commit", "--allow-empty", "-m", "init")
	git("push", "origin", "main")
	var d Draft
	fields := Fields{Section: "wyzx", Title: "题目: test", Slug: "new-article", Date: "2026-12-28", Content: "## 你好\n\n内容"}
	json.Unmarshal(call(t, r, "POST", "drafts", fields, 201), &d)
	base := "drafts/" + d.ID
	d.Content += " updated"
	call(t, r, "PUT", base, d, 200)
	call(t, r, "PUT", base, d, 409)
	call(t, r, "DELETE", base+"?version=1", nil, 409)
	d.Version = 2
	for i := 0; i < 2; i++ {
		call(t, r, "POST", base+"/publish", d, 200)
	}
	if git("rev-list", "--count", "origin/main") != "2" {
		t.Fatal("duplicate publish")
	}
	json.Unmarshal(call(t, r, "POST", "drafts", fields, 201), &d)
	call(t, r, "POST", "drafts/"+d.ID+"/publish", d, 409)
	call(t, r, "DELETE", "drafts/"+d.ID+"?version=1", nil, 204)
	json.Unmarshal(call(t, r, "POST", "articles/wyzx/new-article/edit", nil, 201), &d)
	if d.Content != fields.Content+" updated" || d.Title != fields.Title {
		t.Fatal("roundtrip")
	}
	var other Draft
	json.Unmarshal(call(t, r, "POST", "articles/wyzx/new-article/edit", nil, 201), &other)
	d.Content = "second"
	call(t, r, "PUT", "drafts/"+d.ID, d, 200)
	d.Version++
	call(t, r, "POST", "drafts/"+d.ID+"/publish", d, 200)
	call(t, r, "POST", "drafts/"+other.ID+"/publish", other, 409)
	call(t, r, "POST", "articles/bad/test/edit", nil, 400)
	fields.Section = "fgly"
	fields.Slug = "../bad"
	json.Unmarshal(call(t, r, "POST", "drafts", fields, 201), &d)
	call(t, r, "POST", "drafts/"+d.ID+"/publish", d, 400)
	fields.Slug = "book"
	fields.Group = "书籍"
	json.Unmarshal(call(t, r, "POST", "drafts", fields, 201), &d)
	call(t, r, "POST", "drafts/"+d.ID+"/publish", d, 200)
}
func TestLsky(t *testing.T) {
	if os.Getenv("LIVE_LSKY") != "yes" {
		t.Skip("opt-in Lsky upload")
	}
	s, r := testService(t)
	s.tokenFile = "/token"
	s.uploadURL = "http://host.docker.internal:16/api/v1/upload"
	var d Draft
	json.Unmarshal(call(t, r, "POST", "drafts", Fields{Section: "fgly"}, 201), &d)
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	form.WriteField("draftId", d.ID)
	f, _ := form.CreateFormFile("file", "probe.png")
	pic := im.NewRGBA(im.Rect(0, 0, 48, 48))
	for i := 0; i < 48; i++ {
		pic.Set(i, i, color.RGBA{240, byte(time.Now().UnixNano()), 90, 255})
	}
	png.Encode(f, pic)
	form.Close()
	req := httptest.NewRequest("POST", "/blog/images/upload", &buf)
	req.Header.Set("Content-Type", form.FormDataContentType())
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	var img image
	json.Unmarshal(w.Body.Bytes(), &img)
	defer func() {
		token, _ := os.ReadFile("/token")
		req, _ := http.NewRequest("DELETE", "http://host.docker.internal:16/api/v1/images/"+img.Key, nil)
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
		req.Header.Set("Accept", "application/json")
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		var out struct{ Status bool }
		json.NewDecoder(resp.Body).Decode(&out)
		if !out.Status {
			t.Fatal("cleanup failed", img.Key)
		}
		t.Log("test image deleted")
	}()
	call(t, r, "GET", "drafts/"+d.ID+"/images", nil, 200)
	t.Log("uploaded", img.URL)
	client := http.Client{Timeout: 12 * time.Second}
	res, e := client.Get(img.URL)
	if e != nil {
		t.Log("primary unavailable, checking IPv4")
		res, e = client.Get(strings.Replace(img.URL, "lsky.", "lskyv4.", 1))
	}
	if e != nil {
		t.Log("public loopback unavailable, checking local origin")
		res, e = client.Get(strings.Replace(img.URL, "https://lsky.remnants.cc:2096", "http://host.docker.internal:16", 1))
	}
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if _, e = png.Decode(bytes.NewReader(b)); e != nil {
		t.Fatal("published URL invalid", res.StatusCode)
	}
}
