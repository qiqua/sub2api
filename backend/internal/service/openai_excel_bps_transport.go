package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service/basispoints"
	"github.com/tidwall/gjson"
)

type excelBPSHTTPRejection struct {
	*excelBPSStatusError
	observed int
}

func (r *excelBPSHTTPRejection) UpstreamHTTPStatus() int { return r.observed }
func (r *excelBPSHTTPRejection) Unwrap() error           { return r.excelBPSStatusError }

func validExcelBPSHeader(value string) bool {
	if len(value) == 0 || len(value) > 32<<10 {
		return false
	}
	for i := range len(value) {
		if value[i] < 33 || value[i] > 126 {
			return false
		}
	}
	return true
}

func excelBPSGrantBound(account *Account, grant ExcelRouteGrant) bool {
	return ExcelEligible(account) && grant.Version > 0 && grant.AccountID == account.GetChatGPTAccountID() && grant.UserID == account.GetChatGPTUserID() && validExcelBPSHeader(grant.AccountID) && validExcelBPSHeader(grant.UserID) && validExcelBPSHeader(grant.AccessToken)
}

// The approved audience determines the credential. Never clone incoming headers,
// apply Codex account overrides, follow redirects or replay an accepted POST.
func excelBPSRequest(ctx context.Context, grant ExcelRouteGrant, target, contentType, accept string, body io.Reader) (*http.Request, error) {
	method, token := http.MethodPost, grant.AccessToken
	switch target {
	case basispoints.ResponsesURL, basispoints.AttachmentsURL:
	case basispoints.SearchURL:
		token = grant.SearchAccessToken
	default:
		return nil, &excelBPSStatusError{403, "basispoints_target_denied"}
	}
	if !validExcelBPSHeader(token) || !validExcelBPSHeader(grant.AccountID) || !validExcelBPSHeader(grant.UserID) {
		return nil, &excelBPSStatusError{403, "basispoints_identity_mismatch"}
	}
	req, err := http.NewRequestWithContext(WithHTTPUpstreamRedirectsDisabled(ctx), method, target, body)
	if err != nil {
		return nil, &excelBPSStatusError{400, "basispoints_request_invalid"}
	}
	req.GetBody = nil
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("ChatGPT-Account-Id", grant.AccountID)
	req.Header.Set("Accept", accept)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", contentType)
	}
	return req, nil
}

type excelBPSHeldBody struct {
	io.ReadCloser
	release func()
	exit    *BPSExit
	closed  atomic.Bool
}

func (b *excelBPSHeldBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		if !b.closed.Load() {
			b.exit.ReportTransportFailure(err)
		}
		b.release()
	}
	return n, err
}
func (b *excelBPSHeldBody) Close() error {
	b.closed.Store(true)
	defer b.release()
	return b.ReadCloser.Close()
}

func (s *OpenAIGatewayService) doExcelBPSHTTP(ctx context.Context, account *Account, grant ExcelRouteGrant, exit *BPSExit, model, target, contentType, accept string, body io.Reader) (*http.Response, error) {
	if s.httpUpstream == nil || exit == nil || !excelBPSGrantBound(account, grant) {
		return nil, &excelBPSStatusError{403, "basispoints_authorization_denied"}
	}
	pinned, ok := BPSPinnedExit(ctx, account.ID)
	if !ok || pinned != exit {
		return nil, &excelBPSStatusError{503, "basispoints_exit_unavailable"}
	}
	req, err := excelBPSRequest(ctx, grant, target, contentType, accept, body)
	if err != nil {
		return nil, err
	}
	hold := sync.OnceFunc(exit.HoldAttachment())
	resp, err := doWithPinnedQualityModel(s.httpUpstream, req, exit.ProxyURL, account, model)
	if err != nil || resp == nil || resp.Body == nil {
		hold()
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		exit.ReportTransportFailure(err)
		return nil, &excelBPSStatusError{502, "basispoints_transport_failed"}
	}
	if resp.StatusCode == http.StatusProxyAuthRequired {
		exit.ReportProxyAuth()
	}
	heldBody := io.ReadCloser(&excelBPSHeldBody{ReadCloser: resp.Body, release: hold, exit: exit})
	if target == basispoints.ResponsesURL && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		idleTimeout := 180 * time.Second
		if s.cfg != nil && s.cfg.Gateway.StreamDataIntervalTimeout > 0 {
			idleTimeout = time.Duration(s.cfg.Gateway.StreamDataIntervalTimeout) * time.Second
		}
		heldBody = basispoints.WithProgressTimeout(ctx, heldBody, idleTimeout)
	}
	resp.Body = heldBody
	s.UpdateCodexUsageSnapshotFromHeaders(ctx, account.ID, resp.Header)
	return resp, nil
}

func (s *OpenAIGatewayService) sendExcelBPS(ctx context.Context, account *Account, grant ExcelRouteGrant, exit *BPSExit, model, target, contentType, accept string, body io.Reader) (*http.Response, error) {
	resp, err := s.doExcelBPSHTTP(ctx, account, grant, exit, model, target, contentType, accept, body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	defer func() { _ = resp.Body.Close() }()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, upstreamContextEvidenceLimit+1))
	code := ""
	if readErr == nil && len(raw) <= upstreamContextEvidenceLimit && gjson.ValidBytes(raw) {
		code = gjson.GetBytes(raw, "error.code").String()
	}
	status := resp.StatusCode
	if status < 400 || status > 599 || status == 407 {
		return nil, &excelBPSHTTPRejection{&excelBPSStatusError{502, "basispoints_upstream_unavailable"}, status}
	}
	if readErr == nil && IsUpstreamContextRejection(status, raw) {
		return nil, &excelBPSHTTPRejection{&excelBPSStatusError{400, contextRejectionCode}, status}
	}
	failure := &excelBPSStatusError{status, "basispoints_upstream_rejected"}
	// A tool-specific rejection (search uses a separate audience) cannot revoke
	// the Responses grant. Persist only real Responses HTTP evidence.
	if target != basispoints.ResponsesURL {
		return nil, &excelBPSHTTPRejection{failure, status}
	}
	stateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	var persist error
	switch {
	case status == 401:
		failure.Code = "basispoints_grant_rejected"
		persist = s.excelAuthorization.Reject(stateCtx, account.ID, grant.Version)
	case status == 403 && (code == "basispoints_model_access_changed" || code == "model_not_allowed" || code == "model_not_found"):
		failure.Code = "basispoints_model_not_allowed"
		if s.accountRepo != nil {
			persist = s.accountRepo.SetModelRateLimit(stateCtx, account.ID, "bps:"+model, time.Now().Add(5*time.Minute), failure.Code)
		}
	case status == 403:
		failure.Code = "basispoints_permission_denied"
		switch code {
		case "permission_denied", "permission_error", "insufficient_scope", "workspace_access_denied", "account_access_denied":
			persist = s.excelAuthorization.Forbidden(stateCtx, account.ID, grant.Version, grant.Fence, model)
		}
	case status == 429:
		failure.Code = "basispoints_rate_limited"
		now := time.Now()
		until := now.Add(time.Minute)
		if reset := parseRetryAfterResetTime(resp.Header, now); reset != nil && reset.After(now) {
			until = *reset
		}
		if s.accountRepo != nil {
			persist = s.accountRepo.SetModelRateLimit(stateCtx, account.ID, "bps:"+model, until, failure.Code)
		}
	}
	if persist != nil {
		failure.Code = "basispoints_rejection_state_unavailable"
	}
	return nil, &excelBPSHTTPRejection{failure, status}
}

// ProbeExcel runs one independent short generation on the claimed model. Use the
// low-level transport so a probe rejection cannot trigger another 403 action.
func (s *OpenAIGatewayService) ProbeExcel(ctx context.Context, account *Account, grant ExcelRouteGrant, model string) error {
	ctx = withQualityRouteGroup(ctx, nil)
	if !excelBPSGrantBound(account, grant) || !ExcelProbeModelSupported(account, model) {
		return ErrExcelRejected
	}
	exit, ok := BPSPinnedExit(ctx, account.ID)
	if !ok {
		return ErrExcelUnavailable
	}
	nonce, err := excelRandom()
	if err != nil {
		return ErrExcelUnavailable
	}
	raw, err := json.Marshal(map[string]any{"model": model, "stream": true, "store": false, "reasoning": map[string]string{"effort": "low"}, "input": "Reply with exactly this nonce and nothing else: " + nonce})
	if err != nil {
		return ErrExcelUnavailable
	}
	wire, _, err := basispoints.Prepare(raw, "", nil)
	if err != nil {
		return ErrExcelUnavailable
	}
	resp, err := s.doExcelBPSHTTP(ctx, account, grant, exit, model, basispoints.ResponsesURL, "application/json", "text/event-stream", bytes.NewReader(wire))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return ErrExcelRejected
	}
	if err := readExcelProbeCompletion(resp.Body, model, nonce); err != nil {
		return err
	}
	return ctx.Err()
}

func readExcelProbeCompletion(body io.Reader, model, nonce string) error {
	const maxBytes = 2 << 20
	limited := &io.LimitedReader{R: body, N: maxBytes + 1}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 4096), maxBytes)
	var parser openAICompatSSEFrameParser
	var completed, done bool
	for scanner.Scan() {
		frame, ok := parser.AddLine(scanner.Text())
		if !ok {
			continue
		}
		if done {
			return ErrExcelRejected
		}
		if frame.Data == "[DONE]" && completed && frame.EventType == "" {
			done = true
			continue
		}
		if completed || !gjson.Valid(frame.Data) {
			return ErrExcelRejected
		}
		event := gjson.Parse(frame.Data)
		kind := event.Get("type").String()
		if !strings.HasPrefix(kind, "response.") || (frame.EventType != "" && frame.EventType != kind) || event.Get("error").Type != gjson.Null {
			return ErrExcelRejected
		}
		response := event.Get("response")
		if observed := response.Get("model"); observed.Exists() && (observed.Type != gjson.String || observed.Str != model) {
			return ErrExcelRejected
		}
		if response.Get("error").Type != gjson.Null || response.Get("incomplete_details").Type != gjson.Null {
			return ErrExcelRejected
		}
		switch kind {
		case "response.failed", "response.cancelled", "response.incomplete", "response.error", "response.refusal.delta", "response.refusal.done":
			return ErrExcelRejected
		case "response.completed":
			if response.Get("status").String() != "completed" || response.Get("model").Str != model || response.Get("id").Str == "" || !excelProbeAnswer(response.Get("output"), nonce) {
				return ErrExcelRejected
			}
			completed = true
		}
	}
	if scanner.Err() != nil || limited.N == 0 {
		return ErrExcelUnavailable
	}
	if _, partial := parser.Finish(); partial || !completed {
		return ErrExcelRejected
	}
	return nil
}

func excelProbeAnswer(output gjson.Result, nonce string) bool {
	if !output.IsArray() {
		return false
	}
	var answer strings.Builder
	valid := true
	output.ForEach(func(_, item gjson.Result) bool {
		if status := item.Get("status"); status.Exists() && status.Str != "completed" {
			valid = false
			return false
		}
		if item.Get("type").Str == "reasoning" {
			return true
		}
		content := item.Get("content")
		if item.Get("type").Str != "message" || item.Get("role").Str != "assistant" || !content.IsArray() {
			valid = false
			return false
		}
		content.ForEach(func(_, part gjson.Result) bool {
			text := part.Get("text")
			if part.Get("type").Str != "output_text" || text.Type != gjson.String {
				valid = false
				return false
			}
			_, _ = answer.WriteString(text.Str)
			return true
		})
		return valid
	})
	return valid && strings.TrimSpace(answer.String()) == nonce
}
