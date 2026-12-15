package antigravity

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rumpl/harness"
)

const (
	catalogTimeout    = 5 * time.Second
	catalogSuccessTTL = 30 * time.Second
	catalogFailureTTL = 15 * time.Second
)

var tiers = []harness.Effort{
	harness.EffortLow,
	harness.EffortMedium,
	harness.EffortHigh,
	harness.EffortXHigh,
	harness.EffortMax,
}

type catalogResolution struct {
	base        string
	levels      []harness.Effort
	variantTier harness.Effort
}

// modelCatalog indexes multi-tier model families discovered from `agy models`.
// Only families with >=2 distinct tier-suffixed variants are recognized so
// standalone or custom models never get suffixes stripped.
type modelCatalog struct {
	byBase    map[string]catalogResolution
	byVariant map[string]catalogResolution
}

func (c *modelCatalog) resolve(model string) (catalogResolution, bool) {
	if c == nil {
		return catalogResolution{}, false
	}
	key := strings.ToLower(strings.TrimSpace(model))
	if key == "" {
		return catalogResolution{}, false
	}
	if r, ok := c.byVariant[key]; ok {
		return r, true
	}
	r, ok := c.byBase[key]
	return r, ok
}

func parseModels(output string) *modelCatalog {
	type groupKey struct{ baseID, baseLabel string }
	type candidate struct {
		base  string
		tiers map[harness.Effort]string
	}

	groups := make(map[groupKey]*candidate)
	for line := range strings.SplitSeq(output, "\n") {
		id, label, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "\t")
		id = strings.TrimSpace(id)
		if !ok || id == "" || strings.ContainsAny(id, " \t") {
			continue
		}
		base, tier, ok := splitTier(id)
		if !ok {
			continue
		}
		baseLabel, ok := splitTierLabel(label, tier)
		if !ok {
			continue
		}
		key := groupKey{baseID: strings.ToLower(base), baseLabel: strings.ToLower(baseLabel)}
		g := groups[key]
		if g == nil {
			g = &candidate{base: base, tiers: make(map[harness.Effort]string)}
			groups[key] = g
		}
		if _, exists := g.tiers[tier]; !exists {
			g.tiers[tier] = id
		}
	}

	// Reject ambiguous base IDs shared across conflicting display families.
	byBaseID := make(map[string][]*candidate)
	for key, g := range groups {
		byBaseID[key.baseID] = append(byBaseID[key.baseID], g)
	}

	cat := &modelCatalog{
		byBase:    make(map[string]catalogResolution),
		byVariant: make(map[string]catalogResolution),
	}
	for baseKey, cands := range byBaseID {
		if len(cands) != 1 || len(cands[0].tiers) < 2 {
			continue
		}
		g := cands[0]
		levels := make([]harness.Effort, 0, len(g.tiers))
		for _, tier := range tiers {
			if _, ok := g.tiers[tier]; ok {
				levels = append(levels, tier)
			}
		}
		cat.byBase[baseKey] = catalogResolution{base: g.base, levels: levels}
		for tier, variantID := range g.tiers {
			cat.byVariant[strings.ToLower(variantID)] = catalogResolution{
				base:        g.base,
				levels:      levels,
				variantTier: tier,
			}
		}
	}
	return cat
}

func splitTierLabel(label string, tier harness.Effort) (string, bool) {
	label = strings.TrimSpace(label)
	lower := strings.ToLower(label)
	var suffixes []string
	switch tier {
	case harness.EffortLow:
		suffixes = []string{"(low)"}
	case harness.EffortMedium:
		suffixes = []string{"(medium)"}
	case harness.EffortHigh:
		suffixes = []string{"(high)"}
	case harness.EffortXHigh:
		suffixes = []string{"(extra high)", "(xhigh)"}
	case harness.EffortMax:
		suffixes = []string{"(max)"}
	default:
		return "", false
	}
	for _, suffix := range suffixes {
		if strings.HasSuffix(lower, suffix) {
			if base := strings.TrimSpace(label[:len(label)-len(suffix)]); base != "" {
				return base, true
			}
		}
	}
	return "", false
}

func splitTier(id string) (base string, tier harness.Effort, ok bool) {
	lower := strings.ToLower(id)
	for _, t := range tiers {
		suffix := "-" + string(t)
		if len(id) > len(suffix) && strings.HasSuffix(lower, suffix) {
			return id[:len(id)-len(suffix)], t, true
		}
	}
	return "", "", false
}

type cacheEntry struct {
	catalog   *modelCatalog
	err       error
	expiresAt time.Time
}

type inflightFetch struct {
	done    chan struct{}
	catalog *modelCatalog
	err     error
}

type catalogCache struct {
	lookPath   func(string) (string, error)
	list       func(ctx context.Context, binPath string) (string, error)
	now        func() time.Time
	timeout    time.Duration
	successTTL time.Duration
	failureTTL time.Duration

	mu         sync.Mutex
	generation uint64
	entries    map[string]*cacheEntry
	inflight   map[string]*inflightFetch
}

var defaultCatalog = newCatalogCache(exec.LookPath, listModels, time.Now)

func newCatalogCache(
	lookPath func(string) (string, error),
	list func(ctx context.Context, binPath string) (string, error),
	now func() time.Time,
) *catalogCache {
	return &catalogCache{
		lookPath:   lookPath,
		list:       list,
		now:        now,
		timeout:    catalogTimeout,
		successTTL: catalogSuccessTTL,
		failureTTL: catalogFailureTTL,
		entries:    make(map[string]*cacheEntry),
		inflight:   make(map[string]*inflightFetch),
	}
}

func listModels(ctx context.Context, binPath string) (string, error) {
	cmd := exec.CommandContext(ctx, binPath, "models")
	cmd.Stdin = nil
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func (c *catalogCache) lookupOrStartFlight(ctx context.Context, binPath string, nonBlocking bool) (*modelCatalog, *inflightFetch, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry := c.entries[binPath]
	if entry != nil && c.now().Before(entry.expiresAt) {
		return entry.catalog, nil, true, entry.err
	}

	flight := c.inflight[binPath]
	if flight == nil {
		flight = &inflightFetch{done: make(chan struct{})}
		c.inflight[binPath] = flight
		go c.fetch(context.WithoutCancel(ctx), binPath, c.generation, flight)
	}

	if nonBlocking && entry != nil && entry.err == nil && entry.catalog != nil {
		return entry.catalog, nil, true, nil
	}
	return nil, flight, false, nil
}

func (c *catalogCache) load(ctx context.Context) (*modelCatalog, error) {
	return c.loadMode(ctx, harness.NonBlockingDiscovery(ctx))
}

func (c *catalogCache) loadBlocking(ctx context.Context) (*modelCatalog, error) {
	return c.loadMode(ctx, false)
}

func (c *catalogCache) loadMode(ctx context.Context, nonBlocking bool) (*modelCatalog, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	binPath, err := c.lookPath("agy")
	if err != nil {
		return nil, err
	}
	cat, flight, done, err := c.lookupOrStartFlight(ctx, binPath, nonBlocking)
	if done {
		return cat, err
	}
	if nonBlocking {
		return nil, harness.ErrDiscoveryPending
	}
	select {
	case <-flight.done:
		return flight.catalog, flight.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *catalogCache) invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.generation++
	clear(c.entries)
	clear(c.inflight)
}

func (c *catalogCache) fetch(baseCtx context.Context, binPath string, startGen uint64, flight *inflightFetch) {
	fetchCtx, cancel := context.WithTimeout(baseCtx, c.timeout)
	defer cancel()

	out, err := c.list(fetchCtx, binPath)
	var cat *modelCatalog
	if err == nil {
		cat = parseModels(out)
	}
	ttl := c.successTTL
	if err != nil {
		ttl = c.failureTTL
	}
	expiresAt := c.now().Add(ttl)

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.inflight[binPath] == flight {
		delete(c.inflight, binPath)
	}
	if c.generation == startGen {
		c.entries[binPath] = &cacheEntry{catalog: cat, err: err, expiresAt: expiresAt}
	}
	flight.catalog = cat
	flight.err = err
	close(flight.done)
}

func cloneLevels(levels []harness.Effort) []harness.Effort {
	return slices.Clone(levels)
}
