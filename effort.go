package harness

import (
	"context"
	"errors"
)

// Effort represents a normalized reasoning-effort level supported by harnesses.
type Effort string

const (
	// EffortNone disables reasoning effort when supported by a provider.
	EffortNone Effort = "none"
	// EffortMinimal selects the minimal reasoning effort tier.
	EffortMinimal Effort = "minimal"
	// EffortLow selects the low reasoning effort tier.
	EffortLow Effort = "low"
	// EffortMedium selects the medium reasoning effort tier.
	EffortMedium Effort = "medium"
	// EffortHigh selects the high reasoning effort tier.
	EffortHigh Effort = "high"
	// EffortXHigh selects the extra-high reasoning effort tier.
	EffortXHigh Effort = "xhigh"
	// EffortMax selects the maximum reasoning effort tier.
	EffortMax Effort = "max"
)

// ErrDiscoveryPending is returned by a non-blocking [EffortProvider] lookup
// when capability discovery missed its cache and is running in the background.
var ErrDiscoveryPending = errors.New("harness capability discovery in progress")

// EffortCapabilities describes the selectable reasoning-effort levels for a
// configured provider.
type EffortCapabilities struct {
	// Levels lists the supported effort levels in canonical ascending order.
	// Empty means effort selection is unavailable.
	Levels []Effort
	// Current is the active effort level, or "" while the CLI uses its default.
	Current Effort
}

// EffortProvider is an optional [Provider] capability for harnesses that expose
// selectable reasoning-effort levels.
type EffortProvider interface {
	Provider
	EffortCapabilities(ctx context.Context) (EffortCapabilities, error)
}

type nonBlockingDiscoveryKey struct{}

// WithNonBlockingDiscovery marks ctx so capability lookups return cached data
// immediately (including stale-while-revalidate when available) and warm the
// cache asynchronously on a miss instead of blocking.
func WithNonBlockingDiscovery(ctx context.Context) context.Context {
	return context.WithValue(ctx, nonBlockingDiscoveryKey{}, true)
}

// NonBlockingDiscovery reports whether ctx requested non-blocking discovery.
func NonBlockingDiscovery(ctx context.Context) bool {
	nb, _ := ctx.Value(nonBlockingDiscoveryKey{}).(bool)
	return nb
}

// SupportedEffortLevels returns the reasoning-effort capabilities exposed by p,
// or empty capabilities and a nil error when p does not implement
// [EffortProvider].
func SupportedEffortLevels(ctx context.Context, p Provider) (EffortCapabilities, error) {
	ep, ok := p.(EffortProvider)
	if !ok {
		return EffortCapabilities{}, nil
	}
	return ep.EffortCapabilities(ctx)
}
