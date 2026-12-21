package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestDeleteErrorAccountsDeletesOnlyErrorStatus(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	adminSvc := newStubAdminService()
	adminSvc.accounts = []service.Account{
		{ID: 10, Name: "ok", Status: service.StatusActive},
		{ID: 11, Name: "bad-1", Status: service.StatusError},
		{ID: 12, Name: "bad-2", Status: service.StatusError},
		{ID: 13, Name: "disabled", Status: service.StatusDisabled},
	}

	h := NewAccountHandler(
		adminSvc,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
	)
	router.POST("/api/v1/admin/accounts/delete-error", h.DeleteErrorAccounts)
	router.GET("/api/v1/admin/accounts/iq-summary", h.GetIQSummary)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/delete-error", nil)
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var resp struct {
		Code int `json:"code"`
		Data struct {
			Total      int     `json:"total"`
			Success    int     `json:"success"`
			Failed     int     `json:"failed"`
			SuccessIDs []int64 `json:"success_ids"`
			FailedIDs  []int64 `json:"failed_ids"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Equal(t, 0, resp.Code)
	require.Equal(t, 2, resp.Data.Total)
	require.Equal(t, 2, resp.Data.Success)
	require.Equal(t, 0, resp.Data.Failed)
	require.Equal(t, []int64{11, 12}, resp.Data.SuccessIDs)
	require.Empty(t, resp.Data.FailedIDs)
	require.Equal(t, []int64{11, 12}, adminSvc.deletedAccountIDs)
	require.Equal(t, service.StatusError, adminSvc.lastListAccounts.status)

	adminSvc.iqSummary = &service.AccountIQSummary{
		Total:     10,
		Normal:    6,
		Degraded:  2,
		Error:     1,
		Unchecked: 1,
	}
	iqRec := httptest.NewRecorder()
	iqReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/accounts/iq-summary?platform=openai&plan_type=plus", nil)
	router.ServeHTTP(iqRec, iqReq)
	require.Equal(t, http.StatusOK, iqRec.Code)

	var iqResp struct {
		Code int                      `json:"code"`
		Data service.AccountIQSummary `json:"data"`
	}
	require.NoError(t, json.Unmarshal(iqRec.Body.Bytes(), &iqResp))
	require.Equal(t, int64(10), iqResp.Data.Total)
	require.Equal(t, int64(6), iqResp.Data.Normal)
	require.Equal(t, int64(2), iqResp.Data.Degraded)
}
