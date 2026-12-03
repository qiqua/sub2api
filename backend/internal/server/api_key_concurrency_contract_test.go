//go:build unit

package server_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAPIKeyConcurrencyLimitHTTPContract(t *testing.T) {
	deps := newContractDeps(t)
	headers := map[string]string{"Content-Type": "application/json"}
	const keys = "/api/v1/keys"
	const key = keys + "/100"
	check := func(method, path, request string, expected int) {
		t.Helper()
		status, body := doRequest(t, deps.router, method, path, request, headers)
		require.Equal(t, http.StatusOK, status, body)
		var response struct {
			Data struct {
				Limit *int `json:"concurrency_limit"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal([]byte(body), &response))
		require.NotNil(t, response.Data.Limit)
		require.Equal(t, expected, *response.Data.Limit)
	}
	check(http.MethodPost, keys, `{"name":"limited","concurrency_limit":2147483647}`, 2147483647)
	check(http.MethodPut, key, `{"name":"renamed"}`, 2147483647)
	for _, token := range []string{"null", "false", `"1"`, "[]", "{}", "-1", "1.0", "1.5", "1e2", "2147483648", "9223372036854775808"} {
		t.Run(token, func(t *testing.T) {
			payload := `{"name":"invalid","concurrency_limit":` + token + `}`
			for _, target := range []struct{ method, path string }{{http.MethodPost, keys}, {http.MethodPut, key}} {
				status, body := doRequest(t, deps.router, target.method, target.path, payload, headers)
				require.Equal(t, http.StatusBadRequest, status, body)
				require.Contains(t, body, "concurrency_limit")
			}
		})
	}
	check(http.MethodGet, key, "", 2147483647)
	check(http.MethodPut, key, `{"concurrency_limit":0}`, 0)
	check(http.MethodGet, key, "", 0)
}
