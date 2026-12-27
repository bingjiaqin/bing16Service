package routes

import (
	"net/http/httptest"
	"testing"
)

func TestBlogRoutes(t *testing.T) {
	r := SetUp()
	for _, path := range []string{"/blog/sslx", "/blog/wyzx/test.md"} {
		for _, method := range []string{"POST", "OPTIONS"} {
			req := httptest.NewRequest(method, path, nil)
			req.Header.Set("Origin", "https://remnants.cc")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if method == "POST" && w.Code != 401 || method == "OPTIONS" && w.Code != 204 || w.Header().Get("Access-Control-Allow-Headers") != "Authorization, Content-Type" {
				t.Errorf("%s %s: %d %v", method, path, w.Code, w.Header())
			}
		}
	}
}
