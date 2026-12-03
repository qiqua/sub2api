package service

import (
	"context"
	"errors"
	"strings"
)

// AccountQualityHoldReader reads committed business overlays. It has no owner exception.
type AccountQualityHoldReader interface {
	AccountQualityHeld(ctx context.Context, accountID, groupID int64, finalModel string) (bool, error)
}

type AccountQualityProbeReader interface {
	AccountQualityProbeAllowed(ctx context.Context, accountID, planID, runID int64, requestedModel, finalModel string) (bool, error)
}

var errAccountQualityHeld = errors.New("account route unavailable")

func checkAccountQuality(ctx context.Context, repo AccountRepository, accountID, groupID int64, model string) error {
	reader, ok := repo.(AccountQualityHoldReader)
	if !ok || accountID <= 0 {
		return errAccountQualityHeld
	}
	held, err := reader.AccountQualityHeld(ctx, accountID, groupID, strings.TrimSpace(model))
	if err != nil || held {
		return errAccountQualityHeld
	}
	return nil
}

func checkAccountQualityRoute(ctx context.Context, repo AccountRepository, account *Account, groupID int64, model string) error {
	if account == nil {
		return errAccountQualityHeld
	}
	if groupID == 0 {
		if scope := headerOverrideScopeFromContext(ctx); scope != nil {
			groupID = scope.groupID
		}
	}
	return checkAccountQuality(ctx, repo, account.ID, groupID, model)
}

type accountQualityProbeRunKey struct{}

func withAccountQualityProbeRun(ctx context.Context, run *AccountQualityRun) context.Context {
	return context.WithValue(ctx, accountQualityProbeRunKey{}, run)
}

func qualityProbeRun(ctx context.Context) *AccountQualityRun {
	run, _ := ctx.Value(accountQualityProbeRunKey{}).(*AccountQualityRun)
	return run
}

func authorizeQualityProbe(ctx context.Context, repo AccountRepository, account *Account, model string, run *AccountQualityRun) error {
	if run == nil {
		if !account.Schedulable {
			return errAccountQualityHeld
		}
		return checkAccountQuality(ctx, repo, account.ID, 0, model)
	}
	reader, ok := repo.(AccountQualityProbeReader)
	if !ok || run.AccountID != account.ID || run.ID <= 0 || run.PlanID <= 0 || model == "" {
		return errAccountQualityHeld
	}
	allowed, err := reader.AccountQualityProbeAllowed(ctx, account.ID, run.PlanID, run.ID, run.RequestedModel, model)
	if err != nil || !allowed {
		return errAccountQualityHeld
	}
	return nil
}
