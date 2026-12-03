package service

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Production gateways install this guard on their native transports as well as
// non-HTTP dispatch. Each send consults the committed ownership rows.
type accountQualityRouteGuard struct {
	reader AccountQualityHoldReader
}

// The server's Wire provider requires GatewayAccountRepository. Standalone
// gateways can use repositories with no quality store; never install a guard
// that cannot read holds, or bypass one because a read failed.
func gatewayQualityGuard(repo AccountRepository) *accountQualityRouteGuard {
	reader, ok := repo.(AccountQualityHoldReader)
	if !ok {
		return nil
	}
	// A typed nil is a configured but unavailable reader, not an opt-out.
	if v := reflect.ValueOf(reader); v.Kind() == reflect.Pointer && v.IsNil() {
		reader = nil
	}
	return &accountQualityRouteGuard{reader: reader}
}

func (g *accountQualityRouteGuard) wrap(upstream HTTPUpstream) HTTPUpstream {
	if g == nil || upstream == nil {
		return upstream
	}
	return qualityGuardedHTTP{upstream, g}
}

func (g *accountQualityRouteGuard) route(ctx context.Context, account *Account, groupID int64, finalModel string) error {
	if g == nil {
		return nil
	}
	if account == nil || ctx == nil || groupID < 0 {
		return errAccountQualityHeld
	}
	if scoped, ok := qualityScopedGroup(ctx); !ok || scoped != groupID {
		return errAccountQualityHeld
	}
	return checkAccountQuality(ctx, g.reader, account.ID, groupID, finalModel)
}

func (g *accountQualityRouteGuard) openAI(ctx context.Context, account *Account, groupID *int64, model string, compact bool) bool {
	return g == nil || g.route(ctx, account, derefGroupID(groupID), resolveOpenAIAccountUpstreamModelForRequest(account, model, compact)) == nil
}

type qualityRouteGroupKey struct{}

func withQualityRouteGroup(ctx context.Context, groupID *int64) context.Context {
	id := derefGroupID(groupID)
	if prior, ok := qualityScopedGroup(ctx); ok {
		if prior == id {
			return ctx
		}
		id = -1
	}
	return context.WithValue(ctx, qualityRouteGroupKey{}, id)
}

// Bind the authenticated routing group, including an explicitly ungrouped key.
// Neither client fields nor the selected provider's group can supply this identity.
func withQualityConsumerGroup(ctx context.Context, c *gin.Context) context.Context {
	if c != nil {
		if c.Request != nil {
			if group, ok := qualityScopedGroup(c.Request.Context()); ok {
				ctx = withQualityRouteGroup(ctx, &group)
			}
		}
		if v, exists := c.Get("api_key"); exists {
			if key, ok := v.(*APIKey); ok && key != nil {
				return withQualityRouteGroup(ctx, key.GroupID)
			}
			return context.WithValue(ctx, qualityRouteGroupKey{}, int64(-1))
		}
	}
	return ctx
}

func qualityScopedGroup(ctx context.Context) (int64, bool) {
	scope := headerOverrideScopeFromContext(ctx)
	if id, ok := ctx.Value(qualityRouteGroupKey{}).(int64); ok {
		if scope != nil && scope.groupID != id {
			return -1, true
		}
		return id, true
	}
	if scope != nil {
		return scope.groupID, true
	}
	return -1, false
}

func qualityRouteGroup(ctx context.Context) int64 {
	id, _ := qualityScopedGroup(ctx)
	return id
}

// The immutable request copy is needed only for accounts with restrictions.
// Unknown, streaming or ambiguous bodies cannot select an unchecked default.
func (g *accountQualityRouteGuard) request(req *http.Request, accountID int64) error {
	if g == nil {
		return nil
	}
	if g.reader == nil || req == nil || accountID <= 0 {
		return errAccountQualityHeld
	}
	ctx := req.Context()
	groupID := qualityRouteGroup(ctx)
	if groupID < 0 {
		return errAccountQualityHeld
	}
	held, err := g.reader.AccountQualityHeld(ctx, accountID, groupID, "")
	if err != nil {
		return errAccountQualityHeld
	}
	if !held {
		return nil
	}
	model := qualityHTTPWireModel(req)
	if model == "" {
		return errAccountQualityHeld
	}
	return checkAccountQuality(ctx, g.reader, accountID, groupID, model)
}

func qualityHTTPWireModel(req *http.Request) string {
	if req.URL == nil {
		return ""
	}
	// These native protocols put the authority for model selection in the path.
	// Split escaped segments before decoding (a Bedrock ARN can contain a slash).
	path := req.URL.EscapedPath()
	parent, last := splitLastPath(path)
	switch last {
	case "invoke", "invoke-with-response-stream":
		prefix, model := splitLastPath(parent)
		if strings.HasSuffix(prefix, "/model") {
			decoded, _ := url.PathUnescape(model)
			return decoded
		}
	}
	if strings.HasSuffix(parent, "/models") {
		if sep := strings.LastIndexByte(last, ':'); sep >= 0 {
			switch last[sep+1:] {
			case "generateContent", "streamGenerateContent", "countTokens", "rawPredict", "streamRawPredict":
				decoded, _ := url.PathUnescape(last[:sep])
				return decoded
			}
		}
		return ""
	}
	if req.GetBody == nil || req.Header.Get("Content-Encoding") != "" {
		return ""
	}
	body, err := req.GetBody()
	if err != nil {
		return ""
	}
	defer func() { _ = body.Close() }()
	// Large multipart bodies and requests with repeated model fields have no unambiguous JSON target.
	const limit = 8 << 20
	if req.ContentLength > limit {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil || len(raw) > limit {
		return ""
	}
	model := qualityJSONModel(raw)
	if last == "cachedContents" {
		// Gemini cache creation carries a resource name rather than the bare
		// model ID used by holds (models/ID or .../publishers/google/models/ID).
		prefix, id := splitLastPath(model)
		if (prefix == "models" || strings.HasSuffix(prefix, "/publishers/google/models")) && IsSafeGeminiModelPathSegment(id) {
			return id
		}
		return ""
	}
	return model
}

func splitLastPath(path string) (string, string) {
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		return path[:i], path[i+1:]
	}
	return "", path
}

func qualityJSONModel(raw []byte) string {
	if !gjson.ValidBytes(raw) {
		return ""
	}
	var model string
	obj := gjson.ParseBytes(raw)
	if !obj.IsObject() {
		return ""
	}
	obj.ForEach(func(key, value gjson.Result) bool {
		if strings.EqualFold(key.Str, "model") {
			if key.Str != "model" || model != "" || value.Type != gjson.String || strings.TrimSpace(value.Str) != value.Str || value.Str == "" {
				model = ""
				return false
			}
			model = value.Str
		}
		return true
	})
	return model
}

type qualityGuardedHTTP struct {
	HTTPUpstream
	guard *accountQualityRouteGuard
}

// Cache mutations and grant-bound tool phases pin the model outside the HTTP body.
func doWithPinnedQualityModel(upstream HTTPUpstream, req *http.Request, proxy string, account *Account, model string) (*http.Response, error) {
	if h, ok := upstream.(qualityGuardedHTTP); ok {
		ctx := req.Context()
		if err := h.guard.route(ctx, account, qualityRouteGroup(ctx), model); err != nil {
			return nil, err
		}
		upstream = h.HTTPUpstream
	}
	return upstream.Do(req, proxy, account.ID, account.Concurrency)
}

func (h qualityGuardedHTTP) Do(req *http.Request, proxy string, id int64, concurrency int) (*http.Response, error) {
	if err := h.guard.request(req, id); err != nil {
		return nil, err
	}
	return h.HTTPUpstream.Do(req, proxy, id, concurrency)
}

func (h qualityGuardedHTTP) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, profile *tlsfingerprint.Profile) (*http.Response, error) {
	if err := h.guard.request(req, id); err != nil {
		return nil, err
	}
	return h.HTTPUpstream.DoWithTLS(req, proxy, id, concurrency, profile)
}
