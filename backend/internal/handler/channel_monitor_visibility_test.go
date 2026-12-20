package handler

import (
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestIsAdminOnlyChannelMonitor(t *testing.T) {
	require.True(t, isAdminOnlyChannelMonitor("Core [Admin] Probe", "Default"))
	require.True(t, isAdminOnlyChannelMonitor("Public Name", "VIP 仅管理员 分组"))
	require.True(t, isAdminOnlyChannelMonitor("Probe", "ops-admin-only"))
	require.True(t, isAdminOnlyChannelMonitor("[private] Canary", ""))
	require.False(t, isAdminOnlyChannelMonitor("OpenAI GPT-6.3", "Standard Pool"))
}

func TestIsChannelMonitorAdminRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cUser, _ := gin.CreateTestContext(httptest.NewRecorder())
	cUser.Set(string(middleware.ContextKeyUserRole), "user")
	require.False(t, isChannelMonitorAdminRequest(cUser))

	cAdmin, _ := gin.CreateTestContext(httptest.NewRecorder())
	cAdmin.Set(string(middleware.ContextKeyUserRole), "admin")
	require.True(t, isChannelMonitorAdminRequest(cAdmin))
}
