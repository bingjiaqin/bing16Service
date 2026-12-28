package middleware

import (
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

func BlogCORS() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Writer.Header().Add("Vary", "Origin")
		if c.GetHeader("Origin") == "https://remnants.cc" {
			c.Header("Access-Control-Allow-Origin", "https://remnants.cc")
			c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type")
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		}
		c.Next()
	}
}

func GitHubAuth() gin.HandlerFunc {
	client := &http.Client{
		Timeout:       8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return authenticate(client, viper.GetInt64("auth.admin_id"), viper.GetString("auth.admin_user"))
}

func authenticate(client *http.Client, id int64, login string) gin.HandlerFunc {
	return func(c *gin.Context) {
		reject := func(status int) {
			c.AbortWithStatusJSON(status, gin.H{"status": "fail", "message": http.StatusText(status)})
		}
		fields := strings.Fields(c.GetHeader("Authorization"))
		if len(c.Request.Header.Values("Authorization")) != 1 || len(fields) != 2 ||
			!(strings.EqualFold(fields[0], "token") || strings.EqualFold(fields[0], "Bearer")) {
			reject(http.StatusUnauthorized)
			return
		}
		if id <= 0 || login == "" {
			reject(http.StatusServiceUnavailable)
			return
		}
		req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodGet, "https://api.github.com/user", nil)
		if err != nil {
			reject(http.StatusServiceUnavailable)
			return
		}
		req.Header.Set("Authorization", "Bearer "+fields[1])
		req.Header.Set("Accept", "application/vnd.github+json")
		resp, err := client.Do(req)
		if err != nil {
			reject(http.StatusServiceUnavailable)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized {
			reject(http.StatusUnauthorized)
			return
		}
		var user struct {
			ID    int64  `json:"id"`
			Login string `json:"login"`
		}
		if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&user) != nil || user.ID <= 0 || user.Login == "" {
			reject(http.StatusServiceUnavailable)
			return
		}
		if id != user.ID || !strings.EqualFold(login, user.Login) {
			reject(http.StatusForbidden)
			return
		}
		c.Next()
	}
}

// A single successful identity can be reused briefly for reads and autosaves.
// Publication and removal always revalidate with GitHub.
func StudioAuth() gin.HandlerFunc {
	verify := GitHubAuth()
	var mu sync.Mutex
	var last [32]byte
	var until time.Time
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		key := sha256.Sum256([]byte(c.GetHeader("Authorization")))
		mu.Lock()
		hit := key == last && time.Now().Before(until) && len(c.Request.Header.Values("Authorization")) == 1
		mu.Unlock()
		if hit && (c.Request.Method == "GET" || c.Request.Method == "PUT") {
			c.Next()
			return
		}
		verify(c)
		if !c.IsAborted() && c.Writer.Status() < 400 {
			mu.Lock()
			last = key
			until = time.Now().Add(45 * time.Second)
			mu.Unlock()
		}
	}
}
