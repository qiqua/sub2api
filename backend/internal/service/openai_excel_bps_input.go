package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Wei-Shaw/sub2api/internal/service/basispoints"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type excelBPSSend func(ctx context.Context, target, contentType, accept string, body io.Reader, dispatchModel string) (*http.Response, error)

func excelBPSPostResponses(ctx context.Context, send excelBPSSend, wire []byte) (*http.Response, error) {
	return send(ctx, basispoints.ResponsesURL, "application/json", "text/event-stream", bytes.NewReader(wire), gjson.GetBytes(wire, "model").String())
}

type excelBPSConversion struct {
	*basispoints.Bridge
	search            *basispoints.SearchPlan
	wire              []byte
	model             string
	send              excelBPSSend
	searchCalls       atomic.Int32
	usage             atomic.Pointer[map[string]any]
	correctionFailure atomic.Pointer[excelBPSStatusError]
}

var excelBPSCatalog basispoints.CatalogCache
var excelBPSReplay basispoints.ReplayCache
var excelBPSAttachments basispoints.AttachmentCache

func excelBPSInputScope(c *gin.Context, account *Account, body []byte) string {
	key := getAPIKeyIDFromContext(c)
	thread := resolveOpenAIWSClientThreadID(c, body)
	if thread == "" {
		thread = ExtractClientSessionID(c)
	}
	if thread == "" {
		thread = gjson.GetBytes(body, "prompt_cache_key").String()
	}
	if key <= 0 || thread == "" || len(thread) > 512 {
		if value := c.GetString("excel_bps_transient_scope"); value != "" {
			return value
		}
		value := "transient:" + uuid.NewString()
		c.Set("excel_bps_transient_scope", value)
		return value
	}
	return fmt.Sprintf("%d/%d/%x", account.ID, key, sha256.Sum256([]byte(thread)))
}

func excelBPSSearchType(t string) bool {
	switch t {
	case "web_search", "web_search_preview", "web_search_preview_2025_03_11", "web_search_2025_08_26":
		return true
	}
	return false
}

func excelBPSModes(body []byte, account *Account, compact bool) (images, search bool) {
	input := gjson.GetBytes(body, "input")
	input.ForEach(func(_, item gjson.Result) bool {
		field := "content"
		switch item.Get("type").String() {
		case "", "message", "agent_message":
		case "function_call_output", "custom_tool_call_output":
			field = "output"
		default:
			return true
		}
		item.Get(field).ForEach(func(_, part gjson.Result) bool { images = part.Get("type").String() == "input_image"; return !images })
		return !images
	})
	choice := gjson.GetBytes(body, "tool_choice")
	if compact || choice.String() == "none" {
		return images, false
	}
	search = excelEnabled(account, "openai_excel_bps_web_search_auto") && (!choice.Exists() || choice.String() == "auto")
	gjson.GetBytes(body, "tools").ForEach(func(_, t gjson.Result) bool {
		search = search || excelBPSSearchType(t.Get("type").String())
		return !search
	})
	return images, search || excelBPSSearchType(choice.Get("type").String())
}

func prepareExcelBPS(ctx context.Context, c *gin.Context, account *Account, body []byte, model string, compact bool, send excelBPSSend) ([]byte, *excelBPSConversion, error) {
	invalid := &excelBPSStatusError{400, "basispoints_request_invalid"}
	if len(body) > basispoints.MaxProtocolBodyBytes {
		return nil, nil, &excelBPSStatusError{413, "basispoints_request_too_large"}
	}
	if err := basispoints.ValidateNewAgentMessage(body); err != nil {
		return nil, nil, invalid
	}
	scope := excelBPSInputScope(c, account, body) + "/" + model
	var replay *basispoints.ReplayCache
	var catalog *basispoints.CatalogCache
	if !strings.HasPrefix(scope, "transient:") {
		replay, catalog = &excelBPSReplay, &excelBPSCatalog
	}
	body, err := sjson.SetBytes(body, "model", model)
	if err == nil {
		body, err = sjson.SetBytes(body, "prompt_cache_key", scope)
	}
	if err != nil {
		return nil, nil, invalid
	}
	if excelEnabled(account, "openai_excel_bps_ignore_encrypted_content") {
		body, err = basispoints.StripEncryptedContent(body)
		if err != nil {
			return nil, nil, &excelBPSStatusError{400, "basispoints_encrypted_input_unsupported"}
		}
	}
	if compact {
		h, err := basispoints.InspectImageHistory(body)
		if err != nil {
			return nil, nil, invalid
		}
		input := h.Input
		if input == nil {
			text := gjson.GetBytes(body, "input")
			if text.Type != gjson.String {
				return nil, nil, invalid
			}
			input = []any{map[string]any{"role": "user", "content": text.String()}}
		}
		body, err = h.WithInput(input, true)
		if err != nil {
			return nil, nil, invalid
		}
	}
	images, search := excelBPSModes(body, account, compact)
	if images && !excelEnabled(account, "openai_excel_bps_image") {
		return nil, nil, &excelBPSStatusError{403, "basispoints_image_disabled"}
	}
	if search && !excelEnabled(account, "openai_excel_bps_search") {
		return nil, nil, &excelBPSStatusError{403, "basispoints_search_disabled"}
	}
	body, plan, err := basispoints.NormalizeWebSearchRequest(body, search, search && excelEnabled(account, "openai_excel_bps_web_search_auto"))
	if err != nil {
		return nil, nil, invalid
	}
	native, err := basispoints.PrepareNativeImages(body)
	if err != nil {
		return nil, nil, &excelBPSStatusError{400, "basispoints_invalid_image"}
	}
	prepare := func() ([]byte, *basispoints.Bridge, error) {
		wire, bridge, err := native.PrepareWithCatalog(scope, replay, catalog)
		if err != nil {
			return nil, nil, invalid
		}
		if len(bridge.Warnings) > 0 {
			return nil, nil, &excelBPSStatusError{400, "basispoints_unsupported_tools"}
		}
		wire, err = plan.Attach(wire, bridge)
		if err != nil {
			return nil, nil, invalid
		}
		return wire, bridge, nil
	}
	wire, bridge, err := prepare()
	if err != nil {
		return nil, nil, err
	}
	if native.HasImages() {
		if send == nil {
			return nil, nil, &excelBPSStatusError{503, "basispoints_attachment_unavailable"}
		}
		uploaded, err := native.Upload(ctx, &excelBPSAttachments, scope, func(ctx context.Context, img basispoints.InlineAttachment) (string, error) {
			part, mime, _, err := img.Multipart()
			if err != nil {
				return "", invalid
			}
			response, err := send(ctx, basispoints.AttachmentsURL, mime, "application/json", part, "")
			if err != nil {
				return "", err
			}
			defer func() { _ = response.Body.Close() }()
			raw, err := io.ReadAll(io.LimitReader(response.Body, 65537))
			id := gjson.GetBytes(raw, "openai_file_id").String()
			if err != nil || len(raw) > 65536 || !gjson.ValidBytes(raw) || !basispoints.ValidAttachmentID(id) {
				return "", &excelBPSStatusError{502, "basispoints_attachment_invalid"}
			}
			return id, nil
		})
		if err != nil {
			return nil, nil, err
		}
		wire, bridge, err = bridge.Reprepare(uploaded)
		if err != nil {
			return nil, nil, invalid
		}
		wire, err = plan.Attach(wire, bridge)
		if err != nil {
			return nil, nil, invalid
		}
	}
	return wire, &excelBPSConversion{Bridge: bridge, search: plan, wire: wire, model: model, send: send}, nil
}

func (p *excelBPSConversion) stream(ctx context.Context, upstream io.ReadCloser) io.ReadCloser {
	if p.search != nil {
		return p.streamSearch(ctx, upstream)
	}
	prepared := p.wire
	repair := func(ctx context.Context, failed map[string]any, validation error, observe func(map[string]any)) (map[string]any, error) {
		wire, err := basispoints.BuildToolRepairRequest(prepared, failed, validation)
		if err != nil {
			return nil, err
		}
		resp, err := excelBPSPostResponses(ctx, p.send, wire)
		if err != nil {
			var status *excelBPSStatusError
			if errors.As(err, &status) {
				p.correctionFailure.Store(status)
			}
			return nil, err
		}
		prepared = wire
		closeBody := sync.OnceFunc(func() { _ = resp.Body.Close() })
		defer closeBody()
		stop := context.AfterFunc(ctx, closeBody)
		defer stop()
		return basispoints.ReadToolCorrection(resp.Body, observe)
	}
	return p.StreamWithCorrections(ctx, upstream, repair, func(usage map[string]any) { p.usage.Store(&usage) })
}
