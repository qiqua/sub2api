package service

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/typesafe"
	"github.com/gin-gonic/gin"
)

func (r *manualChallengeRun) configureTypeSafeChoices(choices []string) error {
	if r.mode != AccountTestModeTihu {
		return fmt.Errorf("TypeSafe System One cannot generate HTML or SVG")
	}
	if choices == nil && r.prompt == defaultTihuPrompt && r.expected == defaultTihuAnswer {
		choices = []string{"13", "15", "17", "19", "21"}
	}
	if len(choices) < 2 || len(choices) > 32 {
		return fmt.Errorf("provide between 2 and 32 distinct TypeSafe answer choices")
	}
	r.choices = make(map[string]string, len(choices))
	for _, choice := range choices {
		choice = strings.TrimSpace(choice)
		if choice == "" || len(choice) > 128 || strings.ContainsAny(choice, "\r\n") {
			return fmt.Errorf("each TypeSafe answer choice must be a single line of 1 to 128 bytes")
		}
		if _, ok := r.choices[choice]; ok {
			return fmt.Errorf("TypeSafe answer choices must be distinct")
		}
		r.choices[choice] = choice
	}
	if _, ok := r.choices[r.expected]; !ok {
		return fmt.Errorf("the reference answer must be a listed choice")
	}
	return nil
}

const (
	typeSafeTestDefaultState    = "Sub2API connection test"
	typeSafeTestQuestionID      = "connection_test"
	typeSafeTestMaxPreviewBytes = 2000
)

// testTypeSafeAccountConnection probes a TypeSafe account with a minimal native
// System One request. TypeSafe accounts never speak the Claude protocol, so
// they must not fall through to testClaudeAccountConnection (which would send
// the key to /v1/messages and could misclassify the account).
func (s *AccountTestService) testTypeSafeAccountConnection(c *gin.Context, account *Account, prompt string) error {
	ctx := c.Request.Context()
	if account.Type != AccountTypeAPIKey {
		return s.sendErrorAndEnd(c, fmt.Sprintf("Unsupported account type: %s", account.Type))
	}
	apiKey := account.GetTypeSafeAPIKey()
	if apiKey == "" {
		return s.sendErrorAndEnd(c, "No API key available")
	}
	baseURL, err := s.validateUpstreamBaseURL(account.GetTypeSafeBaseURL())
	if err != nil {
		return s.sendErrorAndEnd(c, fmt.Sprintf("Invalid base URL: %s", err.Error()))
	}

	state := strings.TrimSpace(prompt)
	if state == "" {
		state = typeSafeTestDefaultState
	}
	model := firstNonEmpty(account.GetMappedModel(typesafe.JevLatestModel), typesafe.JevLatestModel)
	questionID := typeSafeTestQuestionID
	question := map[string]any{"type": "noul", "instructions": "Is this text a connection test?"}
	run := manualChallengeFromContext(ctx)
	if run != nil {
		questionID = AccountTestModeTihu
		question = map[string]any{"type": "choice", "instructions": "Solve the question in state and choose its exact answer.", "criteria": run.choices}
	}
	payload, err := json.Marshal(map[string]any{
		"model":     model,
		"state":     state,
		"questions": map[string]any{questionID: question},
	})
	if err != nil {
		return s.sendErrorAndEnd(c, "Failed to create test payload")
	}

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Writer.Flush()

	s.sendEvent(c, TestEvent{Type: "test_start", Model: model})

	req, err := typesafe.NewSystemOneRequest(ctx, baseURL, apiKey, payload)
	if err != nil {
		return s.sendErrorAndEnd(c, "Failed to create request")
	}
	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}
	resp, err := s.httpUpstream.Do(req, proxyURL, account.ID, account.Concurrency)
	if err != nil {
		return s.sendErrorAndEnd(c, fmt.Sprintf("Request failed: %s", sanitizeUpstreamErrorMessage(err.Error())))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		errMsg := fmt.Sprintf("API returned %d: %s", resp.StatusCode, truncateString(string(body), typeSafeTestMaxPreviewBytes))
		// 401/403 表示 API Key 无效或被上游拒绝，标记为 error 状态。
		if (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) && s.accountRepo != nil {
			_ = s.accountRepo.SetError(ctx, account.ID, errMsg)
		}
		return s.sendErrorAndEnd(c, errMsg)
	}

	decoded, err := typesafe.DecodeSystemOneResponse(resp.Body)
	if err != nil {
		return s.sendErrorAndEnd(c, fmt.Sprintf("Invalid System One response: %s", err.Error()))
	}
	text := string(decoded.Body)
	if run != nil {
		var result struct {
			Answers map[string]struct {
				Type   string `json:"type"`
				Choice string `json:"choice"`
			} `json:"answers"`
		}
		if err := json.Unmarshal(decoded.Body, &result); err != nil {
			return s.sendErrorAndEnd(c, "Invalid System One choice response")
		}
		answer := result.Answers[questionID]
		if _, ok := run.choices[answer.Choice]; !ok || answer.Type != "choice" {
			return s.sendErrorAndEnd(c, "System One did not return one of the configured choices")
		}
		text = answer.Choice
	} else {
		text = truncateString(text, typeSafeTestMaxPreviewBytes)
	}
	s.sendEvent(c, TestEvent{Type: "content", Text: text})
	s.sendEvent(c, TestEvent{Type: "test_complete", Success: true})
	return nil
}
