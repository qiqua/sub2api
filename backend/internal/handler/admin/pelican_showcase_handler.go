/**
 * [INPUT]: 依赖本地展示目录（PELICAN_SHOWCASE_DIR / DATA_DIR/pelican-showcase）、JWT_SECRET 派生密钥与 Gin 上下文
 * [OUTPUT]: 对外提供 PelicanShowcaseHandler，承载管理端轮播配置/手动触发、用户端脱敏列表与 HMAC 签名 CSP 隔离渲染端点
 * [POS]: internal/handler/admin 的鹈鹕骑自行车视觉基准展示控制器，同时供管理面与用户监控页复用
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
package admin

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

// ============================================================================
// Constants & Sandbox Freeze Shim
// ============================================================================

const (
	defaultPelicanShowcaseDir       = "/app/data/pelican-showcase"
	defaultPelicanShowcaseInterval  = 30
	defaultPelicanShowcasePerModel  = 5
	maxPelicanShowcasePerModel      = 12
	maxPelicanShowcaseHTMLReadBytes = 256 * 1024

	pelicanRenderBucketSeconds = 7200
	pelicanRenderCSP           = "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; connect-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'"
	pelicanPreviewFreezeShim   = `<style data-pelican-thumb>*,*::before,*::after{animation-play-state:paused!important;transition:none!important}</style><script data-pelican-thumb>(function(){var r=window.requestAnimationFrame.bind(window),st=window.setTimeout.bind(window),n=0;window.requestAnimationFrame=function(cb){if(n>=2)return 0;n++;return r(cb);};window.setInterval=function(){return 0;};window.setTimeout=function(fn,ms){if((ms|0)<=50&&n<2)return st(fn,ms);return 0;};document.addEventListener('DOMContentLoaded',function(){var s=document.querySelectorAll('svg');for(var i=0;i<s.length;i++)if(s[i].pauseAnimations)try{s[i].pauseAnimations();if(s[i].setCurrentTime)s[i].setCurrentTime(0.5);}catch(e){}});})();</script>`
)

var (
	defaultPelicanShowcaseModels    = []string{"gpt-6.3-astra", "gpt-6-astra"}
	pelicanSafeIDPattern            = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,128}$`)
	pelicanHeadOpenPattern          = regexp.MustCompile(`(?i)<head(?:\s[^>]*)?>`)
	pelicanHTMLOpenPattern          = regexp.MustCompile(`(?i)<html(?:\s[^>]*)?>`)
	allowedPelicanShowcaseIntervals = map[int]bool{
		0:   true,
		10:  true,
		30:  true,
		60:  true,
		120: true,
		360: true,
	}
	pelicanRenderSecretOnce sync.Once
	pelicanRenderSecretKey  []byte
)

func injectPelicanPreviewFreezeShim(htmlStr string) string {
	if loc := pelicanHeadOpenPattern.FindStringIndex(htmlStr); loc != nil {
		return htmlStr[:loc[1]] + pelicanPreviewFreezeShim + htmlStr[loc[1]:]
	}
	if loc := pelicanHTMLOpenPattern.FindStringIndex(htmlStr); loc != nil {
		return htmlStr[:loc[1]] + pelicanPreviewFreezeShim + htmlStr[loc[1]:]
	}
	return pelicanPreviewFreezeShim + htmlStr
}

func getPelicanRenderSecret() []byte {
	pelicanRenderSecretOnce.Do(func() {
		if seed := strings.TrimSpace(os.Getenv("JWT_SECRET")); seed != "" {
			sum := sha256.Sum256([]byte("sub2api:pelican-render:" + seed))
			pelicanRenderSecretKey = sum[:]
			return
		}
		buf := make([]byte, 32)
		_, _ = rand.Read(buf)
		pelicanRenderSecretKey = buf
	})
	return pelicanRenderSecretKey
}

func signPelicanRenderToken(stem string, exp int64) string {
	mac := hmac.New(sha256.New, getPelicanRenderSecret())
	_, _ = fmt.Fprintf(mac, "%s:%d", stem, exp)
	return hex.EncodeToString(mac.Sum(nil))
}

func buildPelicanRenderURL(stem string, now time.Time) string {
	exp := ((now.Unix() / pelicanRenderBucketSeconds) + 2) * pelicanRenderBucketSeconds
	sig := signPelicanRenderToken(stem, exp)
	return fmt.Sprintf("/api/v1/pelican-showcase-render/%s?exp=%d&sig=%s", stem, exp, sig)
}

// ============================================================================
// Showcase Data Contracts & Handler
// ============================================================================

type PelicanShowcaseConfig struct {
	IntervalMinutes *int   `json:"interval_minutes"`
	UpdatedAt       string `json:"updated_at,omitempty"`
}

type PelicanShowcaseState struct {
	Models          []string `json:"models"`
	IntervalMinutes int      `json:"interval_minutes"`
	NextIndex       int      `json:"next_index"`
	Running         bool     `json:"running"`
	RunningModel    string   `json:"running_model"`
	LastRunAt       string   `json:"last_run_at"`
	LastModel       string   `json:"last_model"`
	LastError       string   `json:"last_error"`
}

type PelicanShowcaseItem struct {
	ID           string `json:"id"`
	Model        string `json:"model"`
	Title        string `json:"title"`
	CreatedAt    string `json:"created_at"`
	DurationMs   int    `json:"duration_ms"`
	FirstTokenMs int    `json:"first_token_ms"`
	Status       string `json:"status"`
	GroupID      int64  `json:"group_id"`
	GroupName    string `json:"group_name"`
	AccountID    int64  `json:"account_id"`
	AccountName  string `json:"account_name"`
	AccountPlan  string `json:"account_plan"`
	AccountIQ    string `json:"account_iq"`
	HTMLFile     string `json:"html_file"`
	Bytes        int    `json:"bytes"`
	RenderURL    string `json:"render_url,omitempty"`
	HTML         string `json:"html,omitempty"`
}

type PelicanShowcaseGroup struct {
	Model string                `json:"model"`
	Items []PelicanShowcaseItem `json:"items"`
}

type PelicanShowcaseListResponse struct {
	IntervalMinutes int                    `json:"interval_minutes"`
	Models          []string               `json:"models"`
	NextModel       string                 `json:"next_model"`
	Running         bool                   `json:"running"`
	RunningModel    string                 `json:"running_model"`
	LastRunAt       string                 `json:"last_run_at"`
	LastModel       string                 `json:"last_model"`
	LastError       string                 `json:"last_error"`
	TotalCount      int                    `json:"total_count"`
	Groups          []PelicanShowcaseGroup `json:"groups"`
}

type PelicanShowcaseHandler struct {
	baseDir string
}

func NewPelicanShowcaseHandler(baseDir string) *PelicanShowcaseHandler {
	dir := strings.TrimSpace(baseDir)
	if dir == "" {
		dir = strings.TrimSpace(os.Getenv("PELICAN_SHOWCASE_DIR"))
	}
	if dir == "" {
		if dataDir := strings.TrimSpace(os.Getenv("DATA_DIR")); dataDir != "" {
			dir = filepath.Join(dataDir, "pelican-showcase")
		} else {
			dir = defaultPelicanShowcaseDir
		}
	}
	return &PelicanShowcaseHandler{baseDir: filepath.Clean(dir)}
}

func (h *PelicanShowcaseHandler) readConfigInterval() (int, bool) {
	//nolint:gosec // G703: baseDir comes from server startup env configuration, never user input.
	raw, err := os.ReadFile(filepath.Join(h.baseDir, "config.json"))
	if err != nil {
		return 0, false
	}
	var cfg PelicanShowcaseConfig
	if err := json.Unmarshal(raw, &cfg); err != nil || cfg.IntervalMinutes == nil {
		return 0, false
	}
	if !allowedPelicanShowcaseIntervals[*cfg.IntervalMinutes] {
		return 0, false
	}
	return *cfg.IntervalMinutes, true
}

func (h *PelicanShowcaseHandler) readState() PelicanShowcaseState {
	st := PelicanShowcaseState{
		Models:          append([]string(nil), defaultPelicanShowcaseModels...),
		IntervalMinutes: defaultPelicanShowcaseInterval,
	}
	//nolint:gosec // G703: baseDir comes from server startup env configuration, never user input.
	if raw, err := os.ReadFile(filepath.Join(h.baseDir, "state.json")); err == nil {
		var parsed PelicanShowcaseState
		if err := json.Unmarshal(raw, &parsed); err == nil {
			if len(parsed.Models) > 0 {
				st.Models = parsed.Models
			}
			if parsed.IntervalMinutes > 0 {
				st.IntervalMinutes = parsed.IntervalMinutes
			}
			if len(st.Models) > 0 {
				st.NextIndex = ((parsed.NextIndex % len(st.Models)) + len(st.Models)) % len(st.Models)
			}
			st.Running = parsed.Running
			st.RunningModel = parsed.RunningModel
			st.LastRunAt = parsed.LastRunAt
			st.LastModel = parsed.LastModel
			st.LastError = parsed.LastError
		}
	}
	if cfgInterval, ok := h.readConfigInterval(); ok {
		st.IntervalMinutes = cfgInterval
	}
	return st
}

func (h *PelicanShowcaseHandler) readItems() []PelicanShowcaseItem {
	//nolint:gosec // G703: baseDir comes from server startup env configuration, never user input.
	raw, err := os.ReadFile(filepath.Join(h.baseDir, "items.json"))
	if err != nil {
		return nil
	}
	var items []PelicanShowcaseItem
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil
	}
	return items
}

func (h *PelicanShowcaseHandler) readSafeHTML(filename string) (string, error) {
	name := strings.TrimSpace(filename)
	if !strings.HasSuffix(name, ".html") {
		name += ".html"
	}
	stem := strings.TrimSuffix(name, ".html")
	if !pelicanSafeIDPattern.MatchString(stem) || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		return "", infraerrors.BadRequest("INVALID_SHOWCASE_ID", "invalid showcase id")
	}
	htmlRoot := filepath.Clean(filepath.Join(h.baseDir, "html"))
	fullPath := filepath.Clean(filepath.Join(htmlRoot, stem+".html"))
	rel, relErr := filepath.Rel(htmlRoot, fullPath)
	if relErr != nil || rel != stem+".html" {
		return "", infraerrors.BadRequest("INVALID_SHOWCASE_ID", "invalid showcase id")
	}
	//nolint:gosec // G703: stem strictly matched against ^[a-zA-Z0-9._-]{1,128}$ and confined via filepath.Rel.
	info, err := os.Stat(fullPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", infraerrors.NotFound("SHOWCASE_NOT_FOUND", "showcase artwork not found")
		}
		return "", err
	}
	if info.Size() > maxPelicanShowcaseHTMLReadBytes {
		return "", infraerrors.BadRequest("SHOWCASE_TOO_LARGE", "showcase artwork too large")
	}
	//nolint:gosec // G703: confined single-segment HTML file verified above.
	data, err := os.ReadFile(fullPath)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// ============================================================================
// HTTP Endpoints (Admin & Redacted User & Signed CSP Render)
// ============================================================================

func (h *PelicanShowcaseHandler) List(c *gin.Context) {
	h.listInternal(c, false)
}

func (h *PelicanShowcaseHandler) ListForUser(c *gin.Context) {
	h.listInternal(c, true)
}

func (h *PelicanShowcaseHandler) listInternal(c *gin.Context, redact bool) {
	perModel := defaultPelicanShowcasePerModel
	if raw := strings.TrimSpace(c.Query("per_model")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 1 {
			if v > maxPelicanShowcasePerModel {
				v = maxPelicanShowcasePerModel
			}
			perModel = v
		}
	}
	includeHTML := true
	if raw := strings.TrimSpace(c.Query("include_html")); raw == "0" || strings.EqualFold(raw, "false") {
		includeHTML = false
	}

	st := h.readState()
	allItems := h.readItems()

	byModel := make(map[string][]PelicanShowcaseItem, len(st.Models))
	extraModels := make([]string, 0)
	knownModels := make(map[string]struct{}, len(st.Models))
	for _, m := range st.Models {
		knownModels[m] = struct{}{}
	}
	for _, item := range allItems {
		if item.Model == "" {
			continue
		}
		if _, ok := knownModels[item.Model]; !ok {
			knownModels[item.Model] = struct{}{}
			extraModels = append(extraModels, item.Model)
		}
		if len(byModel[item.Model]) >= perModel {
			continue
		}
		if item.HTMLFile != "" {
			stem := strings.TrimSuffix(strings.TrimSpace(item.HTMLFile), ".html")
			if pelicanSafeIDPattern.MatchString(stem) {
				item.RenderURL = buildPelicanRenderURL(stem, time.Now())
			}
			if includeHTML {
				if htmlStr, err := h.readSafeHTML(item.HTMLFile); err == nil {
					item.HTML = htmlStr
				}
			}
		}
		if redact {
			item.GroupID = 0
			item.GroupName = ""
			item.AccountID = 0
			item.AccountName = ""
			item.AccountPlan = ""
			item.AccountIQ = ""
		}
		byModel[item.Model] = append(byModel[item.Model], item)
	}

	modelOrder := append(append([]string(nil), st.Models...), extraModels...)
	groups := make([]PelicanShowcaseGroup, 0, len(modelOrder))
	totalCount := 0
	for _, m := range modelOrder {
		items := byModel[m]
		if items == nil {
			items = []PelicanShowcaseItem{}
		}
		totalCount += len(items)
		groups = append(groups, PelicanShowcaseGroup{
			Model: m,
			Items: items,
		})
	}

	nextModel := ""
	if len(st.Models) > 0 {
		nextModel = st.Models[st.NextIndex%len(st.Models)]
	}
	lastError := st.LastError
	if redact {
		lastError = ""
	}
	response.Success(c, PelicanShowcaseListResponse{
		IntervalMinutes: st.IntervalMinutes,
		Models:          st.Models,
		NextModel:       nextModel,
		Running:         st.Running,
		RunningModel:    st.RunningModel,
		LastRunAt:       st.LastRunAt,
		LastModel:       st.LastModel,
		LastError:       lastError,
		TotalCount:      totalCount,
		Groups:          groups,
	})
}

func (h *PelicanShowcaseHandler) hasCatalogItem(stem string) bool {
	for _, item := range h.readItems() {
		itemStem := strings.TrimSuffix(strings.TrimSpace(item.HTMLFile), ".html")
		if item.ID == stem || itemStem == stem {
			return true
		}
	}
	return false
}

func writePelicanFileAtomic(dir, pattern string, payload []byte, dstPath string) error {
	//nolint:gosec // G304: dir comes from operator server config.
	tmpFile, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	if _, err := tmpFile.Write(payload); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	//nolint:gosec // G703: dstPath comes from operator server config.
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func (h *PelicanShowcaseHandler) GetHTML(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	stem := strings.TrimSuffix(id, ".html")
	if !h.hasCatalogItem(stem) {
		response.ErrorFrom(c, infraerrors.NotFound("SHOWCASE_NOT_FOUND", "showcase item not found"))
		return
	}
	htmlStr, err := h.readSafeHTML(id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"id":   id,
		"html": htmlStr,
	})
}

type pelicanTriggerRequest struct {
	Model string `json:"model"`
}

func (h *PelicanShowcaseHandler) Trigger(c *gin.Context) {
	var req pelicanTriggerRequest
	if c.Request != nil && c.Request.Body != nil {
		dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16384))
		if err := dec.Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			response.ErrorFrom(c, infraerrors.BadRequest("INVALID_REQUEST", "invalid JSON payload"))
			return
		}
	}

	st := h.readState()
	if st.Running {
		response.Success(c, gin.H{
			"accepted":        false,
			"already_running": true,
			"running_model":   st.RunningModel,
		})
		return
	}

	model := strings.TrimSpace(req.Model)
	if model != "" && model != "all" {
		allowed := false
		for _, m := range st.Models {
			if m == model {
				allowed = true
				break
			}
		}
		if !allowed {
			response.ErrorFrom(c, infraerrors.BadRequest("UNSUPPORTED_MODEL", "unsupported showcase model"))
			return
		}
	}

	//nolint:gosec // G703: baseDir comes from operator server config.
	if err := os.MkdirAll(h.baseDir, 0o755); err != nil {
		response.ErrorFrom(c, infraerrors.InternalServer("TRIGGER_FAILED", "failed to prepare showcase directory"))
		return
	}
	payload, _ := json.Marshal(map[string]string{
		"model":        model,
		"requested_at": time.Now().Format(time.RFC3339),
	})
	trigPath := filepath.Join(h.baseDir, ".trigger")
	if err := writePelicanFileAtomic(h.baseDir, ".trigger-*.tmp", payload, trigPath); err != nil {
		response.ErrorFrom(c, infraerrors.InternalServer("TRIGGER_FAILED", "failed to activate trigger file"))
		return
	}

	target := model
	if target == "" && len(st.Models) > 0 {
		target = st.Models[st.NextIndex%len(st.Models)]
	}
	response.Success(c, gin.H{
		"accepted":        true,
		"already_running": false,
		"model":           target,
	})
}

type pelicanSettingsRequest struct {
	IntervalMinutes *int `json:"interval_minutes"`
}

func (h *PelicanShowcaseHandler) UpdateSettings(c *gin.Context) {
	var req pelicanSettingsRequest
	if c.Request == nil || c.Request.Body == nil {
		response.ErrorFrom(c, infraerrors.BadRequest("INVALID_REQUEST", "interval_minutes is required"))
		return
	}
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16384))
	if err := dec.Decode(&req); err != nil || req.IntervalMinutes == nil {
		response.ErrorFrom(c, infraerrors.BadRequest("INVALID_REQUEST", "interval_minutes is required"))
		return
	}
	interval := *req.IntervalMinutes
	if !allowedPelicanShowcaseIntervals[interval] {
		response.ErrorFrom(c, infraerrors.BadRequest("INVALID_INTERVAL", "unsupported interval_minutes (allowed: 0, 10, 30, 60, 120, 360)"))
		return
	}
	//nolint:gosec // G703: baseDir comes from operator server config.
	if err := os.MkdirAll(h.baseDir, 0o755); err != nil {
		response.ErrorFrom(c, infraerrors.InternalServer("SETTINGS_WRITE_FAILED", "failed to prepare showcase directory"))
		return
	}
	updatedAt := time.Now().Format(time.RFC3339)
	payload, err := json.MarshalIndent(PelicanShowcaseConfig{
		IntervalMinutes: &interval,
		UpdatedAt:       updatedAt,
	}, "", "  ")
	if err != nil {
		response.ErrorFrom(c, infraerrors.InternalServer("SETTINGS_WRITE_FAILED", "failed to serialize showcase settings"))
		return
	}
	payload = append(payload, '\n')
	cfgPath := filepath.Join(h.baseDir, "config.json")
	if err := writePelicanFileAtomic(h.baseDir, ".config-*.tmp", payload, cfgPath); err != nil {
		response.ErrorFrom(c, infraerrors.InternalServer("SETTINGS_WRITE_FAILED", "failed to activate showcase settings"))
		return
	}
	response.Success(c, gin.H{
		"interval_minutes": interval,
		"updated_at":       updatedAt,
	})
}

func (h *PelicanShowcaseHandler) RenderHTML(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	stem := strings.TrimSuffix(id, ".html")
	if !pelicanSafeIDPattern.MatchString(stem) || strings.Contains(id, "..") || strings.ContainsAny(id, `/\`) {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}

	expStr := strings.TrimSpace(c.Query("exp"))
	sig := strings.TrimSpace(c.Query("sig"))
	exp, err := strconv.ParseInt(expStr, 10, 64)
	nowUnix := time.Now().Unix()
	if err != nil || sig == "" || exp < nowUnix {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	expected := signPelicanRenderToken(stem, exp)
	if !hmac.Equal([]byte(sig), []byte(expected)) {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}

	htmlStr, err := h.readSafeHTML(stem)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if c.Query("preview") == "1" {
		htmlStr = injectPelicanPreviewFreezeShim(htmlStr)
	}
	maxAge := exp - nowUnix
	if maxAge > 3600 {
		maxAge = 3600
	}
	if maxAge < 0 {
		maxAge = 0
	}
	c.Header("X-Frame-Options", "SAMEORIGIN")
	c.Header("Cross-Origin-Opener-Policy", "same-origin")
	c.Header("Cross-Origin-Resource-Policy", "same-origin")
	c.Header("Content-Security-Policy", pelicanRenderCSP)
	c.Header("Cache-Control", fmt.Sprintf("private, max-age=%d", maxAge))
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(htmlStr))
}
