package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/pkg/typesafe"
	"github.com/gin-gonic/gin"
	"golang.org/x/net/html"
)

const (
	AccountTestModeTihu    = "tihu"
	AccountTestModePelican = "pelican"
	defaultTihuPrompt      = "盒中有 3 颗糖。连续三天，每天先把糖的数量翻倍，再拿走 1 颗。第三天结束后盒中还有多少颗糖？只回答整数。"
	defaultTihuAnswer      = "17"
	defaultPelicanPrompt   = "创建一个独立 HTML，使用内联 SVG 绘制一只鹈鹕骑自行车的循环 2D 动画。只输出 HTML，不要解释。"
	maxChallengeOutput     = 256 << 10
)

type manualChallengeKey struct{}

type manualChallengeRun struct {
	mode, prompt, expected string
	choices                map[string]string
	output                 strings.Builder
	complete, errorSent    bool
	overflow               bool
}

func IsManualChallengeMode(mode string) bool {
	return mode == AccountTestModeTihu || mode == AccountTestModePelican
}

func manualChallengeFromContext(ctx context.Context) *manualChallengeRun {
	run, _ := ctx.Value(manualChallengeKey{}).(*manualChallengeRun)
	return run
}

var nonTextTestModel = regexp.MustCompile(`(?i)(^|[-_/.\s])(image|imagen|imagine|video|veo|sora|audio|voice|tts|stt|asr|speech|transcribe|whisper|realtime|embedding|embeddings|embed|rerank|reranker|moderation|dall-e|cogview|cogvideo|seedream|seedance|wanx)($|[-_/.\s0-9])`)

func isNonTextTestModel(model string) bool {
	return isCodexDedicatedMediaModel(model) || isGrokVideoGenerationModel(model) || nonTextTestModel.MatchString(model)
}

func newManualChallenge(mode, prompt string, opts AccountTestOptions) (*manualChallengeRun, error) {
	if len(prompt) > 16384 || len(opts.ExpectedAnswer) > 1024 {
		return nil, errors.New("test question or reference answer is too long")
	}
	if opts.ImageDataURL != "" || opts.AudioDataURL != "" {
		return nil, errors.New("select a text model for this test")
	}
	run := &manualChallengeRun{mode: mode, prompt: strings.TrimSpace(prompt), expected: strings.TrimSpace(opts.ExpectedAnswer)}
	switch mode {
	case AccountTestModePelican:
		if run.prompt == "" {
			run.prompt = defaultPelicanPrompt
		}
	case AccountTestModeTihu:
		if run.prompt == "" && run.expected == "" {
			run.prompt, run.expected = defaultTihuPrompt, defaultTihuAnswer
		} else if run.prompt == "" || run.expected == "" {
			return nil, errors.New("a custom Tihu question requires both a prompt and a reference answer")
		}
	default:
		return nil, errors.New("unknown account challenge")
	}
	return run, nil
}

func (s *AccountTestService) runManualChallenge(c *gin.Context, account *Account, model, prompt, mode string, opts AccountTestOptions) error {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	if !domain.IsConcretePlatform(account.Platform) || account.IsSyntheticUITest() {
		return s.sendErrorAndEnd(c, "Select an account with a real upstream model")
	}
	model = strings.TrimSpace(model)
	if model == "" {
		switch {
		case account.IsAnthropic() && mode == AccountTestModePelican:
			model = claude.DefaultTestModel
		case account.IsTypeSafe():
			model = typesafe.JevLatestModel
		default:
			return s.sendErrorAndEnd(c, "Select a text model for this test")
		}
	}
	if !qualityModelName.MatchString(model) || isNonTextTestModel(model) || isNonTextTestModel(account.GetMappedModel(model)) {
		return s.sendErrorAndEnd(c, "Select a text model for this test")
	}
	if !account.IsModelSupported(model) {
		return s.sendErrorAndEnd(c, "Model is unavailable for this account")
	}
	run, err := newManualChallenge(mode, prompt, opts)
	if err != nil {
		return s.sendErrorAndEnd(c, err.Error())
	}
	if account.IsTypeSafe() {
		if model != typesafe.JevLatestModel {
			return s.sendErrorAndEnd(c, "Select jev-latest for a TypeSafe test")
		}
		if err := run.configureTypeSafeChoices(opts.AnswerChoices); err != nil {
			return s.sendErrorAndEnd(c, err.Error())
		}
	} else if len(opts.AnswerChoices) != 0 {
		return s.sendErrorAndEnd(c, "Answer choices are only supported on TypeSafe accounts")
	}
	request := c.Request
	ctx := context.WithValue(WithHTTPUpstreamRedirectsDisabled(request.Context()), manualChallengeKey{}, run)
	c.Request = request.WithContext(ctx)
	err = s.testLoadedAccountConnection(c, account, model, run.prompt, AccountTestModeDefault, AccountTestOptions{})
	c.Request = request
	if run.errorSent {
		if err != nil {
			return err
		}
		return errors.New("upstream test failed")
	}
	if err != nil {
		return s.sendErrorAndEnd(c, sanitizeUpstreamErrorMessage(err.Error()))
	}
	if ctx.Err() != nil || !run.complete {
		return s.sendErrorAndEnd(c, "The upstream did not complete the test")
	}
	if err := run.checkAnswer(); err != nil {
		return s.sendErrorAndEnd(c, err.Error())
	}
	s.sendEvent(c, TestEvent{Type: "test_complete", Success: true})
	return nil
}

// Providers report transport completion before the challenge answer has been checked.
func recordManualChallengeEvent(c *gin.Context, event TestEvent) bool {
	if c == nil || c.Request == nil {
		return false
	}
	run := manualChallengeFromContext(c.Request.Context())
	if run == nil {
		return false
	}
	if run.errorSent {
		return true
	}
	switch event.Type {
	case "content":
		if run.overflow || len(event.Text) > maxChallengeOutput-run.output.Len() {
			run.overflow = true
			return true
		}
		_, _ = run.output.WriteString(event.Text)
	case "error":
		run.errorSent = true
	case "test_complete":
		run.complete = event.Success
		return true
	}
	return false
}

func (r *manualChallengeRun) checkAnswer() error {
	if r.overflow {
		return errors.New("test output exceeded the limit")
	}
	answer := strings.TrimSpace(r.output.String())
	if answer == "" {
		return fmt.Errorf("%s output is empty", r.mode)
	}
	if r.mode == AccountTestModeTihu {
		if answer != r.expected {
			return errors.New("answer does not match the reference answer")
		}
	} else if !hasPelicanDocument(answer) {
		return errors.New("pelican output is not HTML or SVG")
	}
	return nil
}

// Tokenize as inert text. A comment mentioning <svg> is not an SVG result.
func hasPelicanDocument(answer string) bool {
	if line, rest, ok := strings.Cut(answer, "\n"); ok && strings.HasPrefix(line, "```") && strings.HasSuffix(rest, "```") {
		answer = strings.TrimSpace(strings.TrimSuffix(rest, "```"))
	}
	z := html.NewTokenizer(strings.NewReader(answer))
	for {
		switch z.Next() {
		case html.CommentToken, html.DoctypeToken:
		case html.TextToken:
			if strings.TrimSpace(string(z.Text())) != "" {
				return false
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			return string(name) == "html" || string(name) == "svg"
		default:
			return false
		}
	}
}

func createPelicanClaudeTestPayload(modelID, prompt string) (map[string]any, error) {
	payload, err := createTestPayload(modelID)
	if err != nil {
		return nil, err
	}
	messages, ok := payload["messages"].([]map[string]any)
	if !ok || len(messages) == 0 {
		return nil, errors.New("missing user message in Claude test payload")
	}
	content, ok := messages[0]["content"].([]map[string]any)
	if !ok || len(content) == 0 {
		return nil, errors.New("missing user content in Claude test payload")
	}
	if value := strings.TrimSpace(prompt); value != "" {
		content[0]["text"] = value
	}
	return payload, nil
}
