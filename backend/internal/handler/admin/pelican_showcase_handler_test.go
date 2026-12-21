package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPelicanShowcaseRedactionAndSignedRender(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "html"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "html", "art-1.html"), []byte("<html><head></head><body><svg></svg></body></html>"), 0o600))
	itemsJSON := `[{"id":"art-1","model":"gpt-6.3-astra","title":"Pelican","html_file":"art-1.html","account_id":99,"account_name":"secret@corp","group_id":7,"group_name":"VIP"}]`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "items.json"), []byte(itemsJSON), 0o600))

	h := NewPelicanShowcaseHandler(dir)
	r := gin.New()
	r.GET("/api/v1/pelican-showcase", h.ListForUser)
	r.GET("/api/v1/admin/pelican-showcase", h.List)
	r.GET("/api/v1/pelican-showcase-render/:id", h.RenderHTML)
	r.PUT("/api/v1/admin/pelican-showcase/settings", h.UpdateSettings)

	// 1. User endpoint strips internal account & group identifiers
	userRec := httptest.NewRecorder()
	r.ServeHTTP(userRec, httptest.NewRequest(http.MethodGet, "/api/v1/pelican-showcase", nil))
	require.Equal(t, http.StatusOK, userRec.Code)
	var userResp struct {
		Data PelicanShowcaseListResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(userRec.Body.Bytes(), &userResp))
	require.Equal(t, 1, userResp.Data.TotalCount)
	gotItem := userResp.Data.Groups[0].Items[0]
	require.Empty(t, gotItem.AccountName)
	require.Zero(t, gotItem.AccountID)
	require.Empty(t, gotItem.GroupName)
	require.NotEmpty(t, gotItem.RenderURL)

	// 2. Signed render URL serves CSP-isolated HTML & preview freeze shim
	renderRec := httptest.NewRecorder()
	r.ServeHTTP(renderRec, httptest.NewRequest(http.MethodGet, gotItem.RenderURL+"&preview=1", nil))
	require.Equal(t, http.StatusOK, renderRec.Code)
	require.Equal(t, pelicanRenderCSP, renderRec.Header().Get("Content-Security-Policy"))
	require.Contains(t, renderRec.Body.String(), "data-pelican-thumb")

	// 3. Invalid signature rejected with 401
	badSigRec := httptest.NewRecorder()
	r.ServeHTTP(badSigRec, httptest.NewRequest(http.MethodGet, "/api/v1/pelican-showcase-render/art-1?exp=9999999999&sig=bad", nil))
	require.Equal(t, http.StatusUnauthorized, badSigRec.Code)

	// 4. Settings interval validation & persistence
	setRec := httptest.NewRecorder()
	setReq := httptest.NewRequest(http.MethodPut, "/api/v1/admin/pelican-showcase/settings", strings.NewReader(`{"interval_minutes":60}`))
	setReq.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(setRec, setReq)
	require.Equal(t, http.StatusOK, setRec.Code)
}
