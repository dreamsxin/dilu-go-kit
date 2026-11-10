package mid

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRequestBodyLimitRejectsOversizedContentLength(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestBodyLimit(4))
	r.POST("/", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("12345"))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d", w.Code)
	}
}

func TestRequestBodyLimitKeeps10MiBDefault(t *testing.T) {
	gin.SetMode(gin.TestMode)
	if DefaultMaxBodyBytes != 10<<20 {
		t.Fatalf("default body limit = %d, want %d", DefaultMaxBodyBytes, 10<<20)
	}
	for _, tt := range []struct {
		name           string
		contentLength  int64
		wantStatusCode int
	}{
		{name: "10 MiB accepted", contentLength: DefaultMaxBodyBytes, wantStatusCode: http.StatusNoContent},
		{name: "over 10 MiB rejected", contentLength: DefaultMaxBodyBytes + 1, wantStatusCode: http.StatusRequestEntityTooLarge},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := gin.New()
			r.Use(RequestBodyLimit(0))
			r.POST("/", func(c *gin.Context) { c.Status(http.StatusNoContent) })
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(""))
			req.ContentLength = tt.contentLength
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tt.wantStatusCode {
				t.Fatalf("status = %d, want %d", w.Code, tt.wantStatusCode)
			}
		})
	}
}
