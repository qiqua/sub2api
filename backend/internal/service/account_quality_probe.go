package service

import (
	"context"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const (
	qualityProbeBodyLimit = 256 << 10
	qualityAnswerLimit    = 256
	qualityProbeTimeout   = 45 * time.Second
)

type qualityQuizItem struct {
	id, prompt, answer string
}

var qualityQuizV1 = [...]qualityQuizItem{
	{"arithmetic", "What is 6 multiplied by 7? Reply with only the integer.", "42"},
	{"ordering", "Choose the second item in alphabetical order: A) zinc, B) lime, C) ash. Reply with only its letter (A, B, or C).", "B"},
	{"remainder", "What is the remainder when 37 is divided by 10? Reply with only the integer.", "7"},
}

var qualityModelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+\[\]-]{0,199}$`)

// ProbeAccountQuality grades a fixed quiz against one account and one resolved model.
// Its transport has no gateway failover, usage reconciliation or quality actions.
func (s *AccountTestService) ProbeAccountQuality(ctx context.Context, accountID int64, requestedModel string, quizVersion string) AccountQualityRound {
	round := AccountQualityRound{Verdict: "unknown"}
	if quizVersion != "quiz-v1" {
		return round
	}
	round.Questions = make([]AccountQualityQuestion, len(qualityQuizV1))
	for i, item := range qualityQuizV1 {
		round.Questions[i] = AccountQualityQuestion{ID: item.id, Prompt: item.prompt, Verdict: "unknown", Reason: "not_attempted"}
	}
	requestedModel = strings.TrimSpace(requestedModel)
	if ctx == nil || s == nil || s.accountRepo == nil || s.httpUpstream == nil || !qualityModelName.MatchString(requestedModel) || ctx.Err() != nil {
		return round
	}
	run := qualityProbeRun(ctx)
	if run != nil && (run.AccountID != accountID || run.RequestedModel != requestedModel || run.QuizVersion != quizVersion) {
		return round
	}
	a, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil || a == nil || a.ID != accountID || a.IsSyntheticUITest() || a.IsShadow() || !a.meetsSchedulingConditions() || !supportsOpenAIRequestModel(a, requestedModel, false) {
		return round
	}
	path, model := s.qualityRoute(ctx, a, requestedModel)
	if path == "" || !qualityModelName.MatchString(model) || a.isModelRateLimitedWithContext(ctx, model) || a.isModelRateLimitedWithContext(ctx, requestedModel) {
		return round
	}
	round.Path, round.ResolvedModel = path, model
	verdict := "pass"
	for i, item := range qualityQuizV1 {
		q := &round.Questions[i]
		if ctx.Err() != nil || authorizeQualityProbe(ctx, s.accountRepo, a, model, run) != nil {
			q.Reason = "probe_unavailable"
			verdict = "unknown"
			break
		}
		s.qualityQuestion(ctx, a, model, path, item, q, run)
		switch q.Verdict {
		case "rate_limited", "auth_error":
			// Further charges cannot improve a round with a hard upstream rejection.
			round.Verdict = q.Verdict
			return round
		case "unknown":
			verdict = "unknown"
		case "fail":
			if verdict == "pass" {
				verdict = "fail"
			}
		}
	}
	if ctx.Err() == nil {
		round.Verdict = verdict
	}
	return round
}

func (s *AccountTestService) qualityQuestion(ctx context.Context, a *Account, model, path string, item qualityQuizItem, q *AccountQualityQuestion, run *AccountQualityRun) {
	ctx, cancel := context.WithTimeout(ctx, qualityProbeTimeout)
	defer cancel()
	req, err := s.qualityRequest(ctx, a, model, path, item.prompt)
	if err != nil || ctx.Err() != nil {
		q.Reason = "request_unavailable"
		return
	}
	resp, err := s.qualitySend(req, a, model, run)
	if err != nil || resp == nil {
		q.Reason = "transport_error"
		return
	}
	if resp.Body != nil {
		defer func() { _ = resp.Body.Close() }()
	}
	q.HTTPStatus = resp.StatusCode
	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		q.Verdict, q.Reason = "rate_limited", "upstream_rate_limited"
		return
	case http.StatusUnauthorized, http.StatusForbidden:
		q.Verdict, q.Reason = "auth_error", "upstream_auth_error"
		return
	case http.StatusOK:
	default:
		q.Reason = "upstream_http_error"
		return
	}
	if resp.Body == nil {
		q.Reason = "missing_body"
		return
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, qualityProbeBodyLimit+1))
	if len(body) > qualityProbeBodyLimit {
		q.Truncated, q.Reason = true, "body_limit"
		return
	}
	if err != nil || ctx.Err() != nil {
		q.Reason = "read_interrupted"
		return
	}
	answer, terminal, clipped := qualityNativeAnswer(path, model, body, resp.Header.Get("Content-Type"), a.IsOpenAI() && a.IsOAuth())
	if clipped || len(answer) > qualityAnswerLimit {
		q.Truncated, q.Reason = true, "answer_truncated"
		return
	}
	if !terminal {
		q.Reason = "missing_complete_answer"
		return
	}
	parsed := qualityParseV1(item, answer)
	if parsed == "" {
		q.Reason = "unparseable_answer"
		return
	}
	// Keep only the closed answer grammar. Prose, headers, JSON and even
	// apparently benign prefixes of oversized output can carry secrets.
	q.Output, q.Parsed = parsed, parsed
	if parsed == item.answer {
		q.Verdict, q.Reason = "pass", "correct_answer"
	} else {
		q.Verdict, q.Reason = "fail", "incorrect_answer"
	}
}

func qualityParseV1(item qualityQuizItem, text string) string {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "```") {
		lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
		if len(lines) != 3 || (lines[0] != "```" && lines[0] != "```text") || lines[2] != "```" {
			return ""
		}
		text = strings.TrimSpace(lines[1])
	}
	if item.id == "ordering" {
		if len(text) == 1 && strings.Contains("ABC", text) {
			return text
		}
		return ""
	}
	if len(text) == 0 || len(text) > 3 || (len(text) > 1 && text[0] == '0') {
		return ""
	}
	for i := range len(text) {
		if text[i] < '0' || text[i] > '9' {
			return ""
		}
	}
	return text
}
