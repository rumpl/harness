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

	mixedAmbiguous := parseModels("foo-low\tA (Low)\nfoo-high\tA (High)\nfoo-medium\tB (Medium)\n")
	for _, id := range []string{"foo", "foo-high"} {
		if _, found := mixedAmbiguous.resolve(id); found {
			t.Fatalf("expected ambiguous base ID %q with singleton conflicting group to be rejected", id)
		}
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
	cp := &cliProvider{parser: newParser()}
	v := cp.NewStreamValidator()

	if err := v.ValidateStreamLine("non-json warning line"); err != nil {
		t.Fatalf("unexpected error on non-json line: %v", err)
	}
	if err := v.ValidateStreamLine(`{"event":"result","result":{"status":"SUCCESS","response":"ok"}}`); err != nil {
		t.Fatalf("unexpected error on success result: %v", err)
	}

	cases := []struct {
		name string
		line string
		want string
	}{
		{
			name: "invalid model",
			line: `{"event":"result","result":{"status":"ERROR","error":"invalid model selection\n(--model \"gemini-4-hydrogen-high\" --effort \"low\")"}}`,
			want: "antigravity: invalid model selection",
		},
		{
			name: "model conflicts with effort",
			line: `{"event":"result","result":{"status":"ERROR","error":"--model gemini-4-hydrogen-high conflicts with --effort low"}}`,
			want: "antigravity: model conflicts with --effort",
		},
		{
			name: "unsupported effort",
			line: `{"event":"result","result":{"status":"ERROR","error":"unsupported effort level foo"}}`,
			want: "antigravity: unsupported effort level",
		},
		{
			name: "untrusted secret error is not leaked",
			line: `{"event":"result","result":{"status":"ERROR","error":"unexpected error: api_key=sk-secret-123"}}`,
			want: "antigravity turn failed",
		},
		{
			name: "empty error",
			line: `{"event":"result","result":{"status":"ERROR"}}`,
			want: "antigravity turn failed",
		},
	}
	for _, tc := range cases {
		err := v.ValidateStreamLine(tc.line)
		if err == nil || err.Error() != tc.want {
			t.Fatalf("%s: got %v, want %q", tc.name, err, tc.want)
		}
		if strings.Contains(err.Error(), "sk-secret-123") {
			t.Fatalf("%s: leaked untrusted stream content: %v", tc.name, err)
		}
	}
	if err := v.EndStream(); err != nil {
		t.Fatalf("unexpected EndStream error: %v", err)
	}

	activeTool := `{"event":"step_update","step_update":{"step_index":1,"state":"ACTIVE","step_type":"tool","tool_name":"bash"}}`
	if events := cp.ParseStreamLine(activeTool); len(events) != 1 || events[0].Type != harness.EventToolCall {
		t.Fatalf("expected initial tool call, got %+v", events)
	}
	// Starting a new validation cycle resets cp.parser so the same step_index works on a new turn.
	cp.NewStreamValidator()
	if events := cp.ParseStreamLine(activeTool); len(events) != 1 || events[0].Type != harness.EventToolCall {
		t.Fatalf("expected tool call after NewStreamValidator reset, got %+v", events)
	}

	// Consecutive resolveExecProvider calls use independent parser state.
	p := New("gemini-4-hydrogen", WithEffort(EffortLow)).(*provider)
	exec1 := p.resolveExecProvider(t.Context())
	if events := exec1.ParseStreamLine(activeTool); len(events) != 1 || events[0].Type != harness.EventToolCall {
		t.Fatalf("expected tool call on exec1, got %+v", events)
	}
	exec2 := p.resolveExecProvider(t.Context())
	if events := exec2.ParseStreamLine(activeTool); len(events) != 1 || events[0].Type != harness.EventToolCall {
		t.Fatalf("expected tool call on independent exec2, got %+v", events)
	}
}

func TestResolveExecProviderAwaitsDiscoveryWhenNonBlockingContext(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	cache := newCatalogCache(
		func(string) (string, error) { return "/bin/agy", nil },
		func(context.Context, string) (string, error) {
			calls.Add(1)
			return sampleModelsOutput, nil
		},
		time.Now,
	)

	p := New("gemini-4-hydrogen-high", WithEffort(EffortLow)).(*provider)
	p.catalog = cache

	nbCtx := harness.WithNonBlockingDiscovery(t.Context())
	if got := p.resolveExecProvider(nbCtx).PrintCommand("hi"); !strings.Contains(got, "--model 'gemini-4-hydrogen'") {
		t.Fatalf("expected execution normalization to await discovery even with non-blocking context, got %q", got)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 discovery call, got %d", calls.Load())
	}

	// Still honors context cancellation while awaiting slow discovery.
	gate := make(chan struct{})
	defer close(gate)
	slowCache := newCatalogCache(
		func(string) (string, error) { return "/bin/agy", nil },
		func(context.Context, string) (string, error) {
			<-gate
			return sampleModelsOutput, nil
		},
		time.Now,
	)
	pSlow := New("gemini-4-hydrogen-high", WithEffort(EffortLow)).(*provider)
	pSlow.catalog = slowCache

	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := pSlow.resolveExecProvider(canceledCtx).PrintCommand("hi"); !strings.Contains(got, "--model 'gemini-4-hydrogen-high'") {
		t.Fatalf("expected canceled normalization to return unchanged model, got %q", got)
	}
}

func TestInvalidateDetachesInflightAndGuardsReplacementFlight(t *testing.T) {
	t.Parallel()
	const (
		twoTiers   = "gemini-4-hydrogen-low\tGemini 4 Hydrogen (Low)\ngemini-4-hydrogen-high\tGemini 4 Hydrogen (High)\n"
		threeTiers = "gemini-4-hydrogen-low\tGemini 4 Hydrogen (Low)\ngemini-4-hydrogen-medium\tGemini 4 Hydrogen (Medium)\ngemini-4-hydrogen-high\tGemini 4 Hydrogen (High)\n"
	)

	started1, gate1 := make(chan struct{}), make(chan struct{})
	started2, gate2 := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32

	cache := newCatalogCache(
		func(string) (string, error) { return "/bin/agy", nil },
		func(context.Context, string) (string, error) {
			switch calls.Add(1) {
			case 1:
				close(started1)
				<-gate1
				return twoTiers, nil
			case 2:
				close(started2)
				<-gate2
				return threeTiers, nil
			default:
				return threeTiers, nil
			}
		},
		time.Now,
	)

	// Start flight 1 and wait until it is in flight.
	if _, err := cache.load(harness.WithNonBlockingDiscovery(t.Context())); !errors.Is(err, harness.ErrDiscoveryPending) {
		t.Fatalf("expected ErrDiscoveryPending, got %v", err)
	}
	<-started1

	cache.mu.Lock()
	flight1 := cache.inflight["/bin/agy"]
	cache.mu.Unlock()
	if flight1 == nil {
		t.Fatal("expected flight 1 in inflight map")
	}

	// Invalidate while flight 1 is running so subsequent lookups cannot join it.
	cache.invalidate()

	// Start caller 2 -> launches replacement flight 2.
	type loadResult struct {
		cat *modelCatalog
		err error
	}
	res2Ch := make(chan loadResult, 1)
	go func() {
		cat, err := cache.load(t.Context())
		res2Ch <- loadResult{cat: cat, err: err}
	}()
	<-started2

	// Finish flight 1 BEFORE flight 2; it must neither cache stale data nor delete flight 2.
	close(gate1)
	<-flight1.done

	cache.mu.Lock()
	f2 := cache.inflight["/bin/agy"]
	entryLen := len(cache.entries)
	cache.mu.Unlock()
	if entryLen != 0 {
		t.Fatalf("stale invalidated flight populated cache entries: %d", entryLen)
	}
	if f2 == nil || f2 == flight1 {
		t.Fatal("stale flight deleted or remained as replacement flight in inflight map")
	}

	// Start caller 3 while flight 2 is still blocked; it must coalesce onto flight 2.
	res3Ch := make(chan loadResult, 1)
	go func() {
		cat, err := cache.load(t.Context())
		res3Ch <- loadResult{cat: cat, err: err}
	}()
	// Wait briefly to confirm caller 3 joins flight 2 instead of launching a 3rd call.
	time.Sleep(20 * time.Millisecond)
	if got := calls.Load(); got != 2 {
		t.Fatalf("expected caller 3 to join replacement flight (2 calls), got %d", got)
	}

	close(gate2)
	for i, ch := range []chan loadResult{res2Ch, res3Ch} {
		r := <-ch
		if r.err != nil {
			t.Fatalf("caller %d failed: %v", i+2, r.err)
		}
		if res, ok := r.cat.resolve("gemini-4-hydrogen"); !ok || len(res.levels) != 3 {
			t.Fatalf("caller %d expected 3-tier catalog, got %+v ok=%v", i+2, res, ok)
		}
	}

	cached, err := cache.load(t.Context())
	if err != nil {
		t.Fatalf("post-recovery cached load failed: %v", err)
	}
	if res, ok := cached.resolve("gemini-4-hydrogen"); !ok || len(res.levels) != 3 {
		t.Fatalf("expected cached 3-tier catalog, got %+v ok=%v", res, ok)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("expected total 2 list calls, got %d", got)
	}
}
