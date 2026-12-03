package service

import (
	"bytes"
	"context"
	"errors"
	"io"

	"github.com/Wei-Shaw/sub2api/internal/service/basispoints"
	"github.com/google/uuid"
)

// The search timeout includes waiting for a slot, as in the pinned protocol.
var excelBPSSearchSlots = make(chan struct{}, 16)

func (p *excelBPSConversion) streamSearch(ctx context.Context, upstream io.ReadCloser) io.ReadCloser {
	return p.StreamWithSearch(ctx, upstream, p.wire, p.search, p.executeSearch, p.continueSearch)
}

func (p *excelBPSConversion) executeSearch(ctx context.Context, query string) (basispoints.SearchResult, error) {
	var empty basispoints.SearchResult
	select {
	case excelBPSSearchSlots <- struct{}{}:
		defer func() { <-excelBPSSearchSlots }()
	case <-ctx.Done():
		return empty, ctx.Err()
	}
	body, err := p.search.SearchRequestBody(p.model, uuid.NewString(), query)
	if err != nil {
		return empty, basispoints.NewSearchFailure("search_http", "request_failed", 0)
	}
	resp, err := p.send(ctx, basispoints.SearchURL, "application/json", "application/json", bytes.NewReader(body), "")
	if err != nil {
		return empty, excelBPSSearchSendError(ctx, "search_http", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
	if err != nil {
		if ctx.Err() != nil {
			return empty, ctx.Err()
		}
		return empty, basispoints.NewSearchFailure("search_result", "read_failed", resp.StatusCode)
	}
	result, err := basispoints.ParseSearchResult(raw)
	if err != nil {
		return empty, basispoints.NewSearchFailure("search_result", "parse_failed", resp.StatusCode)
	}
	p.searchCalls.Add(1)
	return result, nil
}

func (p *excelBPSConversion) continueSearch(ctx context.Context, raw []byte) (io.ReadCloser, error) {
	resp, err := excelBPSPostResponses(ctx, p.send, raw)
	if err != nil {
		return nil, excelBPSSearchSendError(ctx, "model_continuation", err)
	}
	return resp.Body, nil
}

func excelBPSSearchSendError(ctx context.Context, phase string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var observed interface{ UpstreamHTTPStatus() int }
	if errors.As(err, &observed) {
		return basispoints.NewSearchFailure(phase, "http_rejected", observed.UpstreamHTTPStatus())
	}
	var failure *excelBPSStatusError
	if errors.As(err, &failure) && failure.Code == "basispoints_transport_failed" {
		return basispoints.NewSearchFailure(phase, "transport_failed", 0)
	}
	return basispoints.NewSearchFailure(phase, "request_failed", 0)
}
