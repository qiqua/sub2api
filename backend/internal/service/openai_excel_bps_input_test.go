package service

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func excelBPSInputTestContext(key int64, thread string) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	c.Set("api_key", &APIKey{ID: key})
	c.Request.Header.Set("Thread-Id", thread)
	c.Request.Header.Set("Authorization", "Bearer caller-secret")
	return c
}

func TestExcelBPSInputScopesCachedCatalog(t *testing.T) {
	thread := uuid.NewString()
	account := &Account{ID: 40}
	prepare := func(account *Account, key int64, thread, raw string) []byte {
		t.Helper()
		wire, _, err := prepareExcelBPS(context.Background(), excelBPSInputTestContext(key, thread), account, []byte(raw), "selected-model", false, nil)
		require.NoError(t, err)
		require.NotContains(t, string(wire), "caller-secret")
		require.NotContains(t, string(wire), "caller-cache-key")
		return wire
	}
	const first = `{"input":"first","model":"caller-model","prompt_cache_key":"caller-cache-key","tools":[{"type":"function","name":"private_catalog_tool","parameters":{"type":"object"}}]}`
	const next = `{"input":"next"}`
	wire := prepare(account, 6, thread, first)
	require.Equal(t, "selected-model", gjson.GetBytes(wire, "model").String())
	cacheKey := gjson.GetBytes(wire, "prompt_cache_key").String()
	require.NotEmpty(t, cacheKey)
	same := prepare(account, 6, thread, next)
	require.Contains(t, string(same), "private_catalog_tool")
	require.Equal(t, cacheKey, gjson.GetBytes(same, "prompt_cache_key").String())
	for _, other := range [][]byte{
		prepare(account, 7, thread, next),
		prepare(&Account{ID: 41}, 6, thread, next),
		prepare(account, 6, uuid.NewString(), next),
	} {
		require.NotContains(t, string(other), "private_catalog_tool")
		require.NotEqual(t, cacheKey, gjson.GetBytes(other, "prompt_cache_key").String())
	}
	prepare(account, 0, thread, first)
	require.NotContains(t, string(prepare(account, 0, thread, next)), "private_catalog_tool")
}

func TestExcelBPSInputAttributedHistory(t *testing.T) {
	const body = `{"input":[{"type":"agent_message","author":"/root/worker","recipient":"/root","role":"user","content":[{"type":"input_text","text":"A1 changed\nRecalculate totals."}]}]}`
	for _, path := range []string{"/v1/responses", "/v1/responses/compact"} {
		t.Run(path, func(t *testing.T) {
			c := excelBPSInputTestContext(6, uuid.NewString())
			c.Request = httptest.NewRequest("POST", path, nil)
			compact := path == "/v1/responses/compact"
			wire, _, err := prepareExcelBPS(context.Background(), c, &Account{ID: 40}, []byte(body), "gpt-6-astra", compact, nil)
			require.NoError(t, err)
			items := gjson.GetBytes(wire, "input").Array()
			require.NotEmpty(t, items)
			if compact {
				require.Equal(t, "compaction_trigger", items[len(items)-1].Get("type").String())
				items = items[:len(items)-1]
			}
			require.NotEmpty(t, items)
			message := items[len(items)-1]
			require.Equal(t, "message", message.Get("type").String())
			require.Equal(t, "user", message.Get("role").String())
			require.False(t, message.Get("author").Exists())
			require.False(t, message.Get("recipient").Exists())
			require.Contains(t, message.Get("content.0.text").String(), "/root/worker")
			require.Equal(t, "A1 changed\nRecalculate totals.", message.Get("content.1.text").String())
		})
	}
}

func TestExcelBPSInputSiblingCatalogIsolation(t *testing.T) {
	account := &Account{ID: 41}
	c := excelBPSInputTestContext(9, "")
	c.Request.Header.Set("session_id", uuid.NewString())
	const first = `{"input":"first","client_metadata":{"x-codex-turn-metadata":"{\"thread_id\":\"child-a\"}"},"tools":[{"type":"function","name":"sibling_only_tool"}]}`
	const next = `{"input":"next","client_metadata":{"x-codex-turn-metadata":"{\"thread_id\":\"child-b\"}"}}`
	_, _, err := prepareExcelBPS(t.Context(), c, account, []byte(first), "scoped", false, nil)
	require.NoError(t, err)
	wire, _, err := prepareExcelBPS(t.Context(), c, account, []byte(next), "scoped", false, nil)
	require.NoError(t, err)
	require.NotContains(t, string(wire), "sibling_only_tool")
}
