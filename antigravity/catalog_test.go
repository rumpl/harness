package antigravity

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rumpl/harness"
)

const sampleModelsOutput = `gemini-4-neon-high	Gemini 4 Neon (High)
gemini-4-neon-xhigh	Gemini 4 Neon (Extra High)
gemini-4-neon-medium	Gemini 4 Neon (Medium)
gemini-4-neon-low	Gemini 4 Neon (Low)
gemini-4-hydrogen-high	Gemini 4 Hydrogen (High)
gemini-4-hydrogen-medium	Gemini 4 Hydrogen (Medium)
gemini-4-hydrogen-low	Gemini 4 Hydrogen (Low)
gemini-3.1-pro-low	Gemini 3.1 Pro (Low)
gemini-3.1-pro-high	Gemini 3.1 Pro (High)
gemini-pro-orchestrator	Orchestrator
custom-model-high	Custom Model
`

func TestParseModels(t *testing.T) {
	t.Parallel()
	cat := parseModels(sampleModelsOutput)

	res, ok := cat.resolve("gemini-4-neon")
	if !ok {
		t.Fatal("expected gemini-4-neon to resolve")
	}
	wantNeon := []harness.Effort{harness.EffortLow, harness.EffortMedium, harness.EffortHigh, harness.EffortXHigh}
	if !slices.Equal(res.levels, wantNeon) || res.variantTier != "" {
		t.Fatalf("got %+v, want levels=%v variantTier empty", res, wantNeon)
	}

	res, ok = cat.resolve("gemini-4-hydrogen-high")
	if !ok || res.base != "gemini-4-hydrogen" || res.variantTier != harness.EffortHigh {
		t.Fatalf("unexpected resolution for gemini-4-hydrogen-high: %+v ok=%v", res, ok)
	}

	for _, ignored := range []string{"gemini-pro-orchestrator", "custom-model-high"} {
		if _, found := cat.resolve(ignored); found {
			t.Fatalf("expected %q to be ignored", ignored)
		}
	}

	xhighShort := parseModels("m-low\tModel (Low)\nm-xhigh\tModel (xhigh)\n")
	res, ok = xhighShort.resolve("m-xhigh")
	if !ok || !slices.Equal(res.levels, []harness.Effort{harness.EffortLow, harness.EffortXHigh}) {
		t.Fatalf("unexpected xhigh short resolution: %+v ok=%v", res, ok)
	}

	ambiguous := parseModels("foo-low\tA (Low)\nfoo-high\tA (High)\nfoo-medium\tB (Medium)\nfoo-max\tB (Max)\n")
	if _, found := ambiguous.resolve("foo"); found {
		t.Fatal("expected ambiguous base ID to be rejected")
	}
}

func TestEffortCapabilities(t *testing.T) {
	t.Parallel()
	cache := newCatalogCache(
		func(string) (string, error) { return "/bin/agy", nil },
		func(context.Context, string) (string, error) { return sampleModelsOutput, nil },
		time.Now,
	)
	newP := func(model string, opts ...Option) *provider {
		p := New(model, opts...).(*provider)
		p.catalog = cache
		return p
	}

	caps, err := harness.SupportedEffortLevels(t.Context(), newP("gemini-4-neon"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantNeon := []harness.Effort{harness.EffortLow, harness.EffortMedium, harness.EffortHigh, harness.EffortXHigh}
	if !slices.Equal(caps.Levels, wantNeon) || caps.Current != "" {
		t.Fatalf("got %+v, want levels=%v current empty", caps, wantNeon)
	}

	caps, err = harness.SupportedEffortLevels(t.Context(), newP("gemini-4-hydrogen-high"))
	if err != nil || caps.Current != harness.EffortHigh {
		t.Fatalf("got %+v err=%v, want current=high", caps, err)
	}

	caps, err = harness.SupportedEffortLevels(t.Context(), newP("gemini-4-hydrogen-high", WithEffort(EffortLow)))
	if err != nil || caps.Current != harness.EffortLow {
		t.Fatalf("got %+v err=%v, want current=low", caps, err)
	}

	for _, model := range []string{"", "gemini-pro-orchestrator"} {
		caps, err = harness.SupportedEffortLevels(t.Context(), newP(model))
		if err != nil || len(caps.Levels) != 0 {
			t.Fatalf("model=%q: got %+v err=%v, want empty", model, caps, err)
		}
	}

	errCache := newCatalogCache(
		func(string) (string, error) { return "/bin/agy", nil },
		func(context.Context, string) (string, error) { return "", errors.New("boom") },
		time.Now,
	)
	pErr := New("gemini-4-neon").(*provider)
	pErr.catalog = errCache
	if _, err = harness.SupportedEffortLevels(t.Context(), pErr); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expected boom error, got %v", err)
	}
}

func TestCatalogCacheSingleFlightTTLAndNonBlocking(t *testing.T) {
	t.Parallel()
	nowVal := time.Unix(1000, 0)
	var nowMu sync.Mutex
	now := func() time.Time { nowMu.Lock(); defer nowMu.Unlock(); return nowVal }
	advance := func(d time.Duration) { nowMu.Lock(); defer nowMu.Unlock(); nowVal = nowVal.Add(d) }

	var calls atomic.Int32
	gate, started := make(chan struct{}), make(chan struct{})
	var output atomic.Value
	output.Store("gemini-4-hydrogen-low\tGemini 4 Hydrogen (Low)\ngemini-4-hydrogen-high\tGemini 4 Hydrogen (High)\n")
	var fail atomic.Bool

	cache := newCatalogCache(
		func(string) (string, error) { return "/bin/agy", nil },
		func(context.Context, string) (string, error) {
			if calls.Add(1) == 1 {
				close(started)
				<-gate
			}
			if fail.Load() {
				return "", errors.New("temporary failure")
			}
			return output.Load().(string), nil
		},
		now,
	)

	if _, err := cache.load(harness.WithNonBlockingDiscovery(t.Context())); !errors.Is(err, harness.ErrDiscoveryPending) {
		t.Fatalf("expected ErrDiscoveryPending, got %v", err)
	}
	<-started

	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if _, err := cache.load(t.Context()); err != nil {
				t.Errorf("concurrent load failed: %v", err)
			}
		})
	}
	close(gate)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("expected 1 single-flight call, got %d", calls.Load())
	}

	advance(catalogSuccessTTL + time.Second)
	output.Store("gemini-4-hydrogen-low\tGemini 4 Hydrogen (Low)\ngemini-4-hydrogen-medium\tGemini 4 Hydrogen (Medium)\ngemini-4-hydrogen-high\tGemini 4 Hydrogen (High)\n")
	staleCat, err := cache.load(harness.WithNonBlockingDiscovery(t.Context()))
	if err != nil {
		t.Fatalf("stale non-blocking load failed: %v", err)
	}
	if res, ok := staleCat.resolve("gemini-4-hydrogen"); !ok || !slices.Equal(res.levels, []harness.Effort{harness.EffortLow, harness.EffortHigh}) {
		t.Fatalf("unexpected stale catalog resolution: %+v ok=%v", res, ok)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cat, loadErr := cache.load(t.Context()); loadErr == nil {
			if res, ok := cat.resolve("gemini-4-hydrogen"); ok && len(res.levels) == 3 {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	cat, err := cache.load(t.Context())
	if err != nil {
		t.Fatalf("load after background refresh failed: %v", err)
	}
	if res, ok := cat.resolve("gemini-4-hydrogen"); !ok || len(res.levels) != 3 {
		t.Fatalf("expected refreshed 3-tier catalog, got %+v ok=%v", res, ok)
	}

	fail.Store(true)
	cache.invalidate()
	if _, err = cache.load(t.Context()); err == nil || !strings.Contains(err.Error(), "temporary failure") {
		t.Fatalf("expected temporary failure, got %v", err)
	}
	prevCalls := calls.Load()
	if _, err = cache.load(t.Context()); err == nil || calls.Load() != prevCalls {
		t.Fatalf("expected cached failure without extra call, err=%v calls=%d vs %d", err, calls.Load(), prevCalls)
	}

	advance(catalogFailureTTL + time.Second)
	fail.Store(false)
	if _, err = cache.load(t.Context()); err != nil || calls.Load() != prevCalls+1 {
		t.Fatalf("expected recovery after failure TTL, err=%v calls=%d", err, calls.Load())
	}
}

func TestResolveExecProviderAndRunInvalidation(t *testing.T) {
	t.Parallel()
	var listCalls atomic.Int32
	cache := newCatalogCache(
		func(string) (string, error) { return "/bin/agy", nil },
		func(context.Context, string) (string, error) { listCalls.Add(1); return sampleModelsOutput, nil },
		time.Now,
	)
	newP := func(model string, opts ...Option) *provider {
		p := New(model, opts...).(*provider)
		p.catalog = cache
		return p
	}

	if got := newP("gemini-4-hydrogen", WithEffort(EffortLow)).resolveExecProvider(t.Context()).PrintCommand("hi"); !strings.Contains(got, "--model 'gemini-4-hydrogen'") {
		t.Fatalf("unexpected base model cmd: %q", got)
	}
	if got := newP("gemini-4-hydrogen-high").resolveExecProvider(t.Context()).PrintCommand("hi"); !strings.Contains(got, "--model 'gemini-4-hydrogen-high'") {
		t.Fatalf("unexpected unset-effort cmd: %q", got)
	}
	if listCalls.Load() != 0 {
		t.Fatalf("expected 0 catalog calls when skipping lookup, got %d", listCalls.Load())
	}

	cmd := newP("gemini-4-hydrogen-high", WithEffort(EffortLow)).resolveExecProvider(t.Context()).PrintCommand("hi")
	if !strings.Contains(cmd, "--model 'gemini-4-hydrogen'") || !strings.Contains(cmd, "--effort 'low'") {
		t.Fatalf("expected normalized base model + effort, got %q", cmd)
	}
	if listCalls.Load() != 1 {
		t.Fatalf("expected 1 catalog call, got %d", listCalls.Load())
	}

	if got := newP("custom-model-high", WithEffort(EffortLow)).resolveExecProvider(t.Context()).PrintCommand("hi"); !strings.Contains(got, "--model 'custom-model-high'") {
		t.Fatalf("custom model suffix must not be stripped: %q", got)
	}

	pFail := newP("nonexistent-model")
	pFail.model = "gemini-4-hydrogen"
	// Point to missing binary via lookPath to force Run error without external exec.
	pFail.cliProvider = cliProvider{model: "gemini-4-hydrogen", effort: EffortLow, parser: newParser()}
	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := pFail.Run(canceledCtx, "hi", func(Event) {}); err == nil {
		t.Fatal("expected canceled error")
	}
	if len(cache.entries) != 1 {
		t.Fatalf("expected canceled Run to preserve cache, len=%d", len(cache.entries))
	}
}

func TestRunInvalidatesCacheOnNonCanceledFailure(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	cache := newCatalogCache(
		func(string) (string, error) { return "/bin/agy", nil },
		func(context.Context, string) (string, error) { return sampleModelsOutput, nil },
		time.Now,
	)
	if _, err := cache.load(t.Context()); err != nil {
		t.Fatalf("warm cache failed: %v", err)
	}
	p := New("gemini-4-hydrogen", WithEffort(EffortLow)).(*provider)
	p.catalog = cache
	if err := p.Run(t.Context(), "hi", func(Event) {}); err == nil {
		t.Fatal("expected error when agy binary is missing from PATH")
	}
	if len(cache.entries) != 0 {
		t.Fatalf("expected non-canceled failure to invalidate cache, len=%d", len(cache.entries))
	}
}

func TestResultValidator(t *testing.T) {
	t.Parallel()
	v := (&cliProvider{}).NewStreamValidator()

	if err := v.ValidateStreamLine("non-json warning line"); err != nil {
		t.Fatalf("unexpected error on non-json line: %v", err)
	}
	if err := v.ValidateStreamLine(`{"event":"result","result":{"status":"SUCCESS","response":"ok"}}`); err != nil {
		t.Fatalf("unexpected error on success result: %v", err)
	}

	errLine := `{"event":"result","result":{"status":"ERROR","error":"invalid model selection\n(--model \"gemini-4-hydrogen-high\" --effort \"low\")"}}`
	err := v.ValidateStreamLine(errLine)
	if err == nil || !strings.Contains(err.Error(), "antigravity: invalid model selection (--model") {
		t.Fatalf("expected structured antigravity error, got %v", err)
	}

	emptyErrLine := `{"event":"result","result":{"status":"ERROR"}}`
	if err := v.ValidateStreamLine(emptyErrLine); err == nil || err.Error() != "antigravity turn failed" {
		t.Fatalf("expected fallback error, got %v", err)
	}
	if err := v.EndStream(); err != nil {
		t.Fatalf("unexpected EndStream error: %v", err)
	}
}
