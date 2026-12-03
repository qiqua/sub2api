package service

import "context"

// BPSPoolRepository stores the ordered proxy IDs explicitly selected for each account.
// Get returns (nil, nil) for an absent pool and an error for an ineligible owner.
// ListAccountIDs returns eligible configured owners in ascending ID order, strictly after afterID.
// Delete also permits cleanup after the account loses eligibility.
type BPSPoolRepository interface {
	Get(ctx context.Context, accountID int64) (*BPSPoolConfig, error)
	Put(ctx context.Context, accountID int64, config BPSPoolConfig) error
	Delete(ctx context.Context, accountID int64) error
	ListAccountIDs(ctx context.Context, afterID int64, limit int) ([]int64, error)
}
