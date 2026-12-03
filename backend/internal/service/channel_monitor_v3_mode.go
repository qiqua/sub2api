package service

import (
	"context"
	"fmt"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var ErrChannelMonitorInvalidMode = infraerrors.BadRequest("CHANNEL_MONITOR_INVALID_MODE", "channel monitor mode must be v1, v2 or v3")

func (r ChannelMonitorRuntime) V3Active() bool {
	return r.Enabled && r.Mode == ChannelMonitorModeV3
}

// Save only the mode so a stale settings form cannot overwrite unrelated flags.
func (s *SettingService) SetChannelMonitorMode(ctx context.Context, mode string) (string, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case ChannelMonitorModeV1, ChannelMonitorModeV2, ChannelMonitorModeV3:
	default:
		return "", ErrChannelMonitorInvalidMode
	}
	if err := s.settingRepo.Set(ctx, SettingKeyChannelMonitorMode, mode); err != nil {
		return "", fmt.Errorf("set channel monitor mode: %w", err)
	}
	if s.onUpdate != nil {
		s.onUpdate()
	}
	s.notifyChannelMonitorRuntimeListeners()
	return mode, nil
}
