package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestEasyUpstreamPreviewAndApplyAreDeprecated(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewEasyUpstreamHandler(nil, nil)
	router := gin.New()
	router.GET("/platforms", h.Platforms)
	router.POST("/preview", h.Preview)
	router.POST("/apply", h.Apply)
	router.POST("/onboard", h.Onboard)
	router.POST("/confirm", h.Confirm)

	for _, path := range []string{"/preview", "/apply"} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, http.StatusGone, rec.Code)
		require.Equal(t, "true", rec.Header().Get("Deprecation"))
		require.Contains(t, rec.Body.String(), "已停用")
	}

	platforms := httptest.NewRecorder()
	router.ServeHTTP(platforms, httptest.NewRequest(http.MethodGet, "/platforms", nil))
	require.Equal(t, http.StatusOK, platforms.Code)

	for _, path := range []string{"/onboard", "/confirm"} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.NotContains(t, rec.Body.String(), "已停用")
	}
}
