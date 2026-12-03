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

// GatewayAccountRepository is the account provider contract for the server graph.
type GatewayAccountRepository interface {
	AccountRepository
	AccountQualityHoldReader
}

type AccountQualityProbeReader interface {
	AccountQualityProbeAllowed(ctx context.Context, accountID, planID, runID int64, requestedModel, finalModel string) (bool, error)
}

var errAccountQualityHeld = errors.New("account route unavailable")

func checkAccountQuality(ctx context.Context, reader AccountQualityHoldReader, accountID, groupID int64, model string) error {
	if reader == nil || ctx == nil || accountID <= 0 || groupID < 0 {
		return errAccountQualityHeld
	}
	held, err := reader.AccountQualityHeld(ctx, accountID, groupID, strings.TrimSpace(model))
	if err != nil || held {
		return errAccountQualityHeld
	}
	return nil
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
	if ctx == nil || account == nil || account.ID <= 0 {
		return errAccountQualityHeld
	}
	if run == nil {
		if !account.Schedulable {
			return errAccountQualityHeld
		}
		reader, _ := repo.(AccountQualityHoldReader)
		return checkAccountQuality(ctx, reader, account.ID, 0, model)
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
