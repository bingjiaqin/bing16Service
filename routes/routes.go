package routes

import (
	"bing16Service/internal/interface/git"
	"bing16Service/internal/middleware"
	"bing16Service/internal/service/blog"
	"bing16Service/internal/service/sslx"
	"bing16Service/logger"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
)

type ArticleReq struct {
	Context string `json:"context"`
}

var requestID = regexp.MustCompile("^[a-zA-Z0-9_-]{16,80}$")

type SslxReq struct {
	RequestID string `json:"requestId"`
	Data      string `json:"data"`
}

func SetUp() *gin.Engine {
	r := gin.New()
	r.Use(logger.GinLogger(), logger.GinRecovery(true))
	r.GET("/healthz", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.Use(middleware.BlogCORS())
	r.OPTIONS("/blog/sslx", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	r.OPTIONS("/blog/wyzx/:name", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	r.POST("/blog/wyzx/:name", middleware.GitHubAuth(), func(c *gin.Context) {
		var newBlog blog.Blog
		newBlog.Path = "wyzx"
		newBlog.Title = c.Param("name")

		var article ArticleReq
		if err := c.BindJSON(&article); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		newBlog.Context = article.Context
		if err := git.WithWriter(func() error { return blog.AddWyzx(newBlog) }); err != nil {
			c.JSON(500, gin.H{"status": "fail", "message": "Article write failed"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"status":  "success",
			"message": "Add success: " + newBlog.Title,
		})
	})

	r.POST("/blog/sslx", middleware.GitHubAuth(), func(c *gin.Context) {
		var sslxReq SslxReq
		if err := c.BindJSON(&sslxReq); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"status": "fail", "message": "Invalid request: " + err.Error()})
			return
		}

		if strings.TrimSpace(sslxReq.Data) == "" || (sslxReq.RequestID != "" && !requestID.MatchString(sslxReq.RequestID)) {
			c.JSON(400, gin.H{"status": "fail", "message": "Invalid content or request ID"})
			return
		}
		if err := sslx.Add(sslxReq.Data, sslxReq.RequestID); err != nil {
			log.Printf("sslx publish %s: %v", sslxReq.RequestID, err)
			if errors.Is(err, git.ErrConflict) {
				c.JSON(409, gin.H{"status": "fail", "message": "Request ID conflict"})
			} else {
				c.JSON(503, gin.H{"status": "fail", "message": "Publish not confirmed"})
			}
			return
		}
		c.JSON(200, gin.H{"status": "success", "message": "Add success"})
	})
	return r
}
