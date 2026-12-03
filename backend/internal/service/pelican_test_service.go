package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
)

type pelicanTestContextKey struct{}

type pelicanTestRun struct {
	prompt string
	output strings.Builder
}

func pelicanTestRunFromContext(ctx context.Context) (*pelicanTestRun, bool) {
	run, ok := ctx.Value(pelicanTestContextKey{}).(*pelicanTestRun)
	return run, ok
}

func (s *AccountTestService) TestPelicanAccountConnection(c *gin.Context, accountID int64, modelID, prompt, reasoningEffort string) error {
	if c == nil || c.Request == nil || s == nil || s.accountRepo == nil {
		return fmt.Errorf("pelican test is unavailable")
	}

	account, err := s.accountRepo.GetByID(c.Request.Context(), accountID)
	if err != nil || account == nil {
		return s.sendErrorAndEnd(c, "Account not found")
	}
	if account.Platform != PlatformAnthropic || (!account.IsOAuth() && account.Type != AccountTypeAPIKey) {
		return s.sendErrorAndEnd(c, "unsupported_platform: pelican test supports Anthropic OAuth and API key accounts only")
	}

	run := &pelicanTestRun{prompt: strings.TrimSpace(prompt)}
	ctx := context.WithValue(c.Request.Context(), pelicanTestContextKey{}, run)
	c.Request = c.Request.WithContext(ctx)
	c.Set(accountTestSuppressCompletionContextKey, true)
	defer c.Set(accountTestSuppressCompletionContextKey, false)

	if err := s.TestAccountConnection(c, accountID, modelID, run.prompt, AccountTestModeDefault); err != nil {
		return err
	}

	output := strings.TrimSpace(run.output.String())
	if output == "" {
		return s.sendErrorAndEnd(c, "pelican output is empty")
	}
	lower := strings.ToLower(output)
	if !strings.Contains(lower, "<html") && !strings.Contains(lower, "<svg") {
		return s.sendErrorAndEnd(c, "pelican output is not HTML or SVG")
	}

	c.Set(accountTestSuppressCompletionContextKey, false)
	s.sendEvent(c, TestEvent{Type: "test_complete", Success: true})
	return nil
}

func recordPelicanTestEvent(c *gin.Context, event TestEvent) {
	if c == nil || c.Request == nil || event.Type != "content" || event.Text == "" {
		return
	}
	if run, ok := pelicanTestRunFromContext(c.Request.Context()); ok {
		_, _ = run.output.WriteString(event.Text)
	}
}

func pelicanPromptFromContext(c *gin.Context) (string, bool) {
	if c == nil || c.Request == nil {
		return "", false
	}
	run, ok := pelicanTestRunFromContext(c.Request.Context())
	if !ok {
		return "", false
	}
	return run.prompt, true
}

func createPelicanClaudeTestPayload(modelID, prompt string) (map[string]any, error) {
	payload, err := createTestPayload(modelID)
	if err != nil {
		return nil, err
	}
	messages, ok := payload["messages"].([]map[string]any)
	if !ok || len(messages) == 0 {
		return payload, nil
	}
	content, ok := messages[0]["content"].([]map[string]any)
	if !ok || len(content) == 0 {
		return payload, nil
	}
	if value := strings.TrimSpace(prompt); value != "" {
		content[0]["text"] = value
	}
	return payload, nil
}
