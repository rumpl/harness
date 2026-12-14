package harness

import (
	"context"
	"slices"
	"testing"
)

type plainTestProvider struct{}

func (plainTestProvider) Name() string                    { return "plain" }
func (plainTestProvider) PrintCommand(string) string      { return "plain" }
func (plainTestProvider) InteractiveArgs(string) []string { return nil }
func (plainTestProvider) ParseStreamLine(string) []Event  { return nil }

type effortTestProvider struct {
	plainTestProvider

	caps EffortCapabilities
	err  error
}

func (p effortTestProvider) EffortCapabilities(context.Context) (EffortCapabilities, error) {
	return p.caps, p.err
}

func TestSupportedEffortLevels(t *testing.T) {
	t.Parallel()

	caps, err := SupportedEffortLevels(t.Context(), plainTestProvider{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(caps.Levels) != 0 || caps.Current != "" {
		t.Fatalf("got %+v, want empty capabilities", caps)
	}

	want := EffortCapabilities{
		Levels:  []Effort{EffortLow, EffortHigh},
		Current: EffortHigh,
	}
	caps, err = SupportedEffortLevels(t.Context(), effortTestProvider{caps: want})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !slices.Equal(caps.Levels, want.Levels) || caps.Current != want.Current {
		t.Fatalf("got %+v, want %+v", caps, want)
	}
}

func TestNonBlockingDiscoveryContext(t *testing.T) {
	t.Parallel()

	if NonBlockingDiscovery(t.Context()) {
		t.Fatal("expected NonBlockingDiscovery to be false by default")
	}
	ctx := WithNonBlockingDiscovery(t.Context())
	if !NonBlockingDiscovery(ctx) {
		t.Fatal("expected NonBlockingDiscovery to be true")
	}
}
