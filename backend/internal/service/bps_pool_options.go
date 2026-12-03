package service

import (
	"context"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
)

type BPSProxyOption struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func (p *BPSExitPool) Options(ctx context.Context, page, pageSize int, search string) ([]BPSProxyOption, int64, error) {
	if page < 1 || page > 1000000 || pageSize < 1 || pageSize > 100 || len(search) > 256 {
		return nil, 0, infraerrors.BadRequest("BPS_PROXY_QUERY_INVALID", "Invalid proxy search or page")
	}
	repo, ok := p.proxies.(interface {
		ListOptions(context.Context, pagination.PaginationParams, string) ([]Proxy, *pagination.PaginationResult, error)
	})
	if !ok {
		return nil, 0, ErrBPSPoolStale
	}
	rows, result, err := repo.ListOptions(ctx, pagination.PaginationParams{Page: page, PageSize: pageSize}, strings.TrimSpace(search))
	if err != nil {
		return nil, 0, err
	}
	options := make([]BPSProxyOption, 0, len(rows))
	now := p.now()
	for _, row := range rows {
		if row.IsActive() && !row.IsExpired(now) {
			options = append(options, BPSProxyOption{ID: row.ID, Name: row.Name})
		}
	}
	return options, result.Total, nil
}
