package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

type ExcelPreparation struct {
	PlanID           int64 `json:"plan_id,omitempty"`
	AwaitingCallback bool  `json:"awaiting_callback,omitempty"`
}

type ExcelStatus struct {
	State            string           `json:"state"`
	Reason           string           `json:"reason"`
	Ready            bool             `json:"ready"`
	Configured       bool             `json:"configured"`
	AuthorizeAllowed bool             `json:"authorize_allowed"`
	ProbeAllowed     bool             `json:"probe_allowed"`
	Preparation      ExcelPreparation `json:"preparation"`
	History          []ExcelEvent     `json:"history"`
}

func (s *ExcelAuthorizationService) Status(ctx context.Context, id int64) (ExcelStatus, error) {
	status := ExcelStatus{State: "missing", Configured: s.provider != nil && s.cipher != nil}
	a, err := s.accounts.GetByID(ctx, id)
	if err != nil {
		return status, err
	}
	p, err := s.Policy(ctx)
	if err != nil {
		return status, err
	}
	r, err := s.store.Load(ctx, id)
	if err != nil {
		return status, err
	}
	status.History, err = s.store.History(ctx, id)
	if err != nil {
		return status, err
	}
	if status.History == nil {
		status.History = []ExcelEvent{}
	}
	status.Preparation, err = s.store.Preparation(ctx, id)
	if err != nil {
		return status, err
	}
	if r != nil {
		status.State = r.State
	}
	eligible := ExcelEligible(a)
	bound := eligible && a.GetChatGPTAccountID() != "" && a.GetChatGPTUserID() != ""
	status.AuthorizeAllowed = status.Configured && p.Enabled && bound
	status.ProbeAllowed = status.AuthorizeAllowed && r != nil && r.State == "forbidden" && excelIdentityMatches(a, r) && s.canProbe(p, a)
	models, _ := excelModelList(a.Extra["openai_excel_bps_models"])
	switch {
	case !eligible:
		status.Reason = "ineligible"
	case !p.Enabled:
		status.Reason = "global_disabled"
	case !bound:
		status.Reason = "identity_missing"
	case !status.Configured:
		status.Reason = "provider_unconfigured"
	case r != nil && r.State == "forbidden":
		status.Reason = "permission_denied"
	case status.Preparation.PlanID != 0:
		status.Reason = "authorization_required"
	case !excelEnabled(a, excelIntent):
		status.Reason = "account_disabled"
	case r == nil:
		status.Reason = "authorization_required"
	case r.State != "ready":
		status.Reason = "reauthorize"
	case !excelIdentityMatches(a, r):
		status.Reason = "identity_mismatch"
	case !excelEnabled(a, "openai_excel_bps_all_models") && len(models) == 0:
		status.Reason = "no_models"
	default:
		t, err := s.readTokens(a, r)
		if errors.Is(err, ErrExcelRejected) {
			status.Reason = "reauthorize"
			break
		}
		if err != nil {
			return status, err
		}
		status.Ready = true
		status.Reason = "ready"
		if !t.ExpiresAt.After(time.Now().Add(time.Minute)) {
			status.Reason = "refresh_due"
		}
	}
	return status, nil
}

// RouteReady lets the gateway stay native while authorization is pending without reserving a BPS exit.
func (s *ExcelAuthorizationService) RouteReady(ctx context.Context, a *Account, model, mode string) (bool, error) {
	if s == nil || s.provider == nil || !ExcelModelCandidate(a, model, mode) {
		return false, nil
	}
	p, err := s.Policy(ctx)
	if err != nil || !p.Enabled {
		return false, err
	}
	current, err := s.accounts.GetByID(ctx, a.ID)
	if err != nil {
		return false, err
	}
	if !ExcelModelCandidate(current, model, mode) {
		return false, nil
	}
	r, err := s.store.Load(ctx, a.ID)
	if err != nil || r == nil || r.State != "ready" || !excelIdentityMatches(a, r) || !excelIdentityMatches(current, r) {
		return false, err
	}
	_, err = s.readTokens(current, r)
	if errors.Is(err, ErrExcelRejected) {
		return false, nil
	}
	return err == nil, err
}

func (s *ExcelAuthorizationService) SetProbeExit(fn func(context.Context, *Account, func(context.Context) error) error) {
	s.probeExit = fn
}
func (s *ExcelAuthorizationService) SetGroupBindingValidator(fn func(context.Context, []int64) error) {
	s.validateGroups = fn
}

func (s *ExcelAuthorizationService) canProbe(p ExcelPolicy, a *Account) bool {
	return s.provider != nil && s.probe != nil && s.probeExit != nil && p.Enabled && p.RecoveryProbe && p.AutoDisable403 &&
		ExcelEligible(a) && a.IsSchedulable() && excelEnabled(a, "openai_excel_bps_recovery_probe") && excelEnabled(a, "openai_excel_bps_auto_disable_403")
}

// ExcelProbeModelSupported checks scope without enabling ordinary traffic on a held account.
func ExcelProbeModelSupported(a *Account, model string) bool {
	if !ExcelEligible(a) || len(model) > 256 || !excelOpaque(model) || strings.Contains(model, "*") || isRetiredOpenAISubscriptionModel(a, model) || isOpenAIImageGenerationModel(model) {
		return false
	}
	if excelEnabled(a, "openai_excel_bps_all_models") {
		return true
	}
	models, ok := excelModelList(a.Extra["openai_excel_bps_models"])
	return ok && slices.Contains(models, model)
}

func (s *ExcelAuthorizationService) Probe(ctx context.Context, id int64) error {
	claim, err := s.store.ClaimProbe(ctx, id)
	if err != nil {
		return err
	}
	return s.probeClaim(ctx, claim)
}

func (s *ExcelAuthorizationService) probeClaim(ctx context.Context, claim ExcelProbeClaim) error {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	p, err := s.Policy(ctx)
	if err != nil {
		return err
	}
	a, err := s.accounts.GetByID(ctx, claim.AccountID)
	if err != nil {
		return err
	}
	if !s.canProbe(p, a) || a.ID != claim.AccountID || !ExcelProbeModelSupported(a, claim.Model) || a.isRateLimitActiveForKey("bps:"+claim.Model) {
		return ErrExcelConsent
	}
	groupID, _ := excelGroupID(a.Extra["openai_excel_bps_recovery_group_id"])
	if groupID > 0 && p.RecoveryGroupID > 0 {
		if p.RecoveryGroupID != groupID || s.validateGroups == nil {
			return ErrExcelConflict
		}
		if err := s.validateGroups(ctx, []int64{groupID}); err != nil {
			return ErrExcelConsent
		}
	}
	r, err := s.store.Load(ctx, a.ID)
	if err != nil {
		return err
	}
	if r == nil || r.State != "forbidden" || r.Version != claim.Version || !excelIdentityMatches(a, r) {
		return ErrExcelConflict
	}
	return s.probeExit(ctx, a, func(pinned context.Context) error {
		// A probe spends the existing Excel grant exclusively. Refreshing it could
		// change the credentials and grant version after the claim was acquired.
		tokens, err := s.readTokens(a, r)
		if err != nil {
			return err
		}
		if !tokens.ExpiresAt.After(time.Now().Add(25 * time.Second)) {
			return ErrExcelRejected
		}
		if err := s.store.BeginProbe(pinned, claim); err != nil {
			return err
		}
		if err := s.probe.ProbeExcel(pinned, a, *s.grant(tokens, r), claim.Model); err != nil {
			return ErrExcelUnavailable
		}
		return s.store.Recover(pinned, a.ID, claim.Version)
	})
}

func (s *ExcelAuthorizationService) Start() {
	s.workerMu.Lock()
	defer s.workerMu.Unlock()
	if s.cancel != nil || s.provider == nil || s.probe == nil || s.probeExit == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.cancel, s.done = cancel, done
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				// One claim at a time avoids reserving a batch that can expire before use.
				claims, err := s.store.ClaimProbes(ctx, 1)
				if err == nil && len(claims) > 0 {
					_ = s.probeClaim(ctx, claims[0])
				}
			}
		}
	}()
}

func (s *ExcelAuthorizationService) Stop() {
	s.workerMu.Lock()
	defer s.workerMu.Unlock()
	if s.cancel != nil {
		s.cancel()
		<-s.done
		s.cancel = nil
		s.done = nil
	}
}
