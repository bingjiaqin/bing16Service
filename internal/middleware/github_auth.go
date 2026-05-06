package middleware

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

type GitHubUser struct {
	Login string `json:"login"`
}

func GitHubAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		auth := c.GetHeader("Authorization")
		if auth == "" {
			// 没有 token，降级放行
			log.Printf("[GitHubAuth] no token, fallback pass")
			c.Next()
			return
		}

		// format: "token <token>" 或 "Bearer <token>"
		token := strings.TrimPrefix(auth, "token ")
		token = strings.TrimPrefix(token, "Bearer ")
		token = strings.TrimSpace(token)

		if token == "" {
			log.Printf("[GitHubAuth] empty token after trim, fallback pass")
			c.Next()
			return
		}

		// 调用 GitHub API 验证 token
		login, err := validateGitHubToken(token)
		if err != nil {
			// GitHub API 超时/网络错误，降级放行
			log.Printf("[GitHubAuth] GitHub API error: %v, fallback pass", err)
			c.Next()
			return
		}

		// 检查是否为 admin 用户
		adminUser := viper.GetString("auth.admin_user")
		if login != adminUser {
			log.Printf("[GitHubAuth] user %s != admin %s, reject", login, adminUser)
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"status":  "fail",
				"message": "not authorized",
			})
			return
		}

		log.Printf("[GitHubAuth] user %s authorized", login)
		c.Next()
	}
}

// validateGitHubToken 调用 GitHub API 验证 token，返回 login
func validateGitHubToken(token string) (string, error) {
	client := &http.Client{Timeout: 5 * time.Second}

	req, err := http.NewRequest("GET", "https://api.github.com/user", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "token "+token)
	req.Header.Set("Accept", "application/vnd.github.v3+json")

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return "", nil
	}

	var user GitHubUser
	if err := json.NewDecoder(resp.Body).Decode(&user); err != nil {
		return "", err
	}

	return user.Login, nil
}