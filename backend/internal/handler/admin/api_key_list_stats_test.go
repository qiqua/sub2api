package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAdminAPIKeyListsExposeConcurrencyLimit(t *testing.T) {
	router, svc := setupAdminRouter()
	svc.apiKeys[0].ConcurrencyLimit = 9
	for _, path := range []string{"/api/v1/admin/users/1/api-keys", "/api/v1/admin/groups/2/api-keys"} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			require.Equal(t, http.StatusOK, rec.Code)
			var response struct {
				Data struct {
					Items []map[string]json.RawMessage `json:"items"`
				} `json:"data"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
			require.Len(t, response.Data.Items, 1)
			require.JSONEq(t, "9", string(response.Data.Items[0]["concurrency_limit"]))
			require.NotContains(t, response.Data.Items[0], "waiting_count")
		})
	}
}
