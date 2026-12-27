package middleware

import (
	"errors"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type mockTransport func(*http.Request) (*http.Response, error)

func (f mockTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAuth(t *testing.T) {
	const owner = `{"id":42,"login":"owner"}`
	for _, tc := range []struct {
		header string
		code   int
		body   string
		want   int
	}{
		{"", 0, "", 401}, {"Basic fake", 0, "", 401}, {"token", 0, "", 401},
		{"token fake", 401, "", 401}, {"token fake", 200, `{"id":43,"login":"owner"}`, 403},
		{"token fake", 200, `{"id":42,"login":"other"}`, 403},
		{"token fake", 200, "{}", 503}, {"token fake", 200, "bad", 503}, {"token fake", 502, "", 503}, {"token fake", 0, "", 503},
		{"token fake", 200, owner, 204}, {"Bearer fake", 200, owner, 204},
	} {
		client := &http.Client{Transport: mockTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != "https://api.github.com/user" || r.Header.Get("Authorization") != "Bearer fake" {
				t.Fatal("wrong outbound request")
			}
			if tc.code == 0 {
				return nil, errors.New("offline")
			}
			return &http.Response{StatusCode: tc.code, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})}
		router := gin.New()
		called := false
		router.POST("/", authenticate(client, 42, "owner"), func(c *gin.Context) { called = true; c.Status(204) })
		req := httptest.NewRequest("POST", "/", nil)
		req.Header.Set("Authorization", tc.header)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != tc.want || called != (tc.want == 204) {
			t.Errorf("%+v got %d called=%t", tc, w.Code, called)
		}
	}
}
