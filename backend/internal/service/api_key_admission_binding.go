package service

import (
	"context"
	"reflect"
	"slices"
	"time"
)

// AcquireInferenceAdmission uses the same Redis owner as the Key dashboard and
// the Live handoff. Existing unlimited keys keep their user-slot statistics path.
func (s *APIKeyService) AcquireInferenceAdmission(ctx context.Context, key *APIKey) (*APIKeyAdmission, error) {
	if key == nil || s == nil || s.concurrencyService == nil || s.cfg == nil {
		return nil, ErrAPIKeyAdmissionUnavailable
	}
	queue := s.cfg.Gateway.APIKeyQueue
	return s.concurrencyService.AcquireAPIKeyAdmission(ctx, key.ID, key.ConcurrencyLimit, queue.MaxWaiting, time.Duration(queue.TimeoutSeconds)*time.Second)
}

// SameAPIKeyBillingRoute compares the billing agreement at entry with the one
// just read for this credential. Model and capability permissions are checked
// separately against the new grant by the normal ingress and routing policies.
func SameAPIKeyBillingRoute(before, after *APIKey) bool {
	if before == nil || after == nil || before.ID != after.ID || before.UserID != after.UserID ||
		derefGroupID(before.GroupID) != derefGroupID(after.GroupID) ||
		NormalizeAPIKeyRoutingMode(before.RoutingMode) != NormalizeAPIKeyRoutingMode(after.RoutingMode) ||
		!slices.Equal(before.AutoRouteGroupIDs, after.AutoRouteGroupIDs) {
		return false
	}
	a, b := before.Group, after.Group
	if a == nil || b == nil {
		return a == b
	}
	return a.ID == b.ID && a.Platform == b.Platform && a.SubscriptionType == b.SubscriptionType &&
		a.RateMultiplier == b.RateMultiplier && a.PeakRateEnabled == b.PeakRateEnabled &&
		a.PeakStart == b.PeakStart && a.PeakEnd == b.PeakEnd && a.PeakRateMultiplier == b.PeakRateMultiplier &&
		a.LongContextPricingEnabled == b.LongContextPricingEnabled && reflect.DeepEqual(a.ModelPricing, b.ModelPricing) &&
		a.ImageCountBilling == b.ImageCountBilling && a.ImageRateIndependent == b.ImageRateIndependent &&
		a.ImageRateMultiplier == b.ImageRateMultiplier && equalAdmissionPrice(a.ImagePrice1K, b.ImagePrice1K) &&
		equalAdmissionPrice(a.ImagePrice2K, b.ImagePrice2K) && equalAdmissionPrice(a.ImagePrice4K, b.ImagePrice4K) &&
		a.BatchImageDiscountMultiplier == b.BatchImageDiscountMultiplier && a.BatchImageHoldMultiplier == b.BatchImageHoldMultiplier &&
		a.VideoRateIndependent == b.VideoRateIndependent && a.VideoRateMultiplier == b.VideoRateMultiplier &&
		equalAdmissionPrice(a.VideoPrice480P, b.VideoPrice480P) && equalAdmissionPrice(a.VideoPrice720P, b.VideoPrice720P) &&
		equalAdmissionPrice(a.VideoPrice1080P, b.VideoPrice1080P) && reflect.DeepEqual(a.VideoModelPrices, b.VideoModelPrices) &&
		a.FreeOpenAIFast == b.FreeOpenAIFast && a.ForceOpenAIFast == b.ForceOpenAIFast && a.ForceOpenAIUltrafast == b.ForceOpenAIUltrafast &&
		equalAdmissionPrice(a.WebSearchPricePerCall, b.WebSearchPricePerCall) && equalAdmissionPrice(a.SearchPricePer1k, b.SearchPricePer1k) &&
		equalAdmissionPrice(a.AudioRealtimePricePerMin, b.AudioRealtimePricePerMin) &&
		equalAdmissionPrice(a.AudioTTSPricePerMillionChars, b.AudioTTSPricePerMillionChars) && equalAdmissionPrice(a.AudioSTTPricePerHour, b.AudioSTTPricePerHour)
}

func equalAdmissionPrice(a, b *float64) bool {
	return a == b || a != nil && b != nil && *a == *b
}
