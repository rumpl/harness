// Package antigravity provides a [harness.Provider] implementation for the
// Antigravity CLI agent (binary name: "agy").
package antigravity

import (
	"context"
	"fmt"
	"strings"

	"github.com/rumpl/harness"
)

// Effort controls the reasoning effort level passed to the Antigravity CLI.
type Effort string

const (
	// EffortLow selects low reasoning effort.
	EffortLow Effort = "low"
	// EffortMedium selects medium reasoning effort.
	EffortMedium Effort = "medium"
	// EffortHigh selects high reasoning effort.
	EffortHigh Effort = "high"
	// EffortXHigh selects extra-high reasoning effort.
	EffortXHigh Effort = "xhigh"
	// EffortMax selects maximum reasoning effort.
	EffortMax Effort = "max"
)

// Option configures an Antigravity provider.
type Option func(*provider)

// WithEffort sets the --effort flag.
func WithEffort(e Effort) Option {
	return func(p *provider) { p.effort = e }
}

type cliProvider struct {
	model  string
	effort Effort
	parser *parser
}

type provider struct {
	cliProvider

	catalog *catalogCache
}

// New creates an Antigravity [harness.Provider] for the given model. An empty
// model lets the CLI pick its own default.
func New(model string, opts ...Option) harness.Provider {
	p := &provider{
		cliProvider: cliProvider{model: model, parser: newParser()},
		catalog:     defaultCatalog,
	}
	for _, o := range opts {
		o(p)
	}
	return p
}

func (p *cliProvider) Name() string { return "antigravity" }

func (p *cliProvider) PrintCommand(prompt string) string {
	return p.printCommand("", prompt)
}

func (p *cliProvider) ResumeCommand(sessionID, prompt string) string {
	return p.printCommand(sessionID, prompt)
}

func (p *cliProvider) printCommand(sessionID, prompt string) string {
	modelFlag := ""
	if p.model != "" {
		modelFlag = " --model " + harness.ShellEscape(p.model)
	}
	effortFlag := ""
	if p.effort != "" {
		effortFlag = " --effort " + harness.ShellEscape(string(p.effort))
	}
	resumeFlag := ""
	if sessionID != "" {
		resumeFlag = " --resume " + harness.ShellEscape(sessionID)
	}
	return fmt.Sprintf(
		"agy --dangerously-skip-permissions --output-format stream-json%s%s%s -p %s",
		modelFlag,
		effortFlag,
		resumeFlag,
		harness.ShellEscape(prompt),
	)
}

// PrintArgs returns the executable and arguments for a fresh turn.
func (p *cliProvider) PrintArgs(prompt string) []string {
	return p.printArgs("", prompt)
}

// ResumeArgs returns the executable and arguments for an existing session.
func (p *cliProvider) ResumeArgs(sessionID, prompt string) []string {
	return p.printArgs(sessionID, prompt)
}

func (p *cliProvider) printArgs(sessionID, prompt string) []string {
	args := []string{"agy", "--dangerously-skip-permissions", "--output-format", "stream-json"}
	if p.model != "" {
		args = append(args, "--model", p.model)
	}
	if p.effort != "" {
		args = append(args, "--effort", string(p.effort))
	}
	if sessionID != "" {
		args = append(args, "--resume", sessionID)
	}
	return append(args, "-p", prompt)
}

func (p *cliProvider) InteractiveArgs(_ string) []string {
	args := []string{"agy", "--dangerously-skip-permissions"}
	if p.model != "" {
		args = append(args, "--model", p.model)
	}
	if p.effort != "" {
		args = append(args, "--effort", string(p.effort))
	}
	return args
}

func (p *cliProvider) ParseStreamLine(line string) []Event {
	if p.parser == nil {
		p.parser = newParser()
	}
	return p.parser.parseLine(line)
}

// EffortCapabilities resolves the account's confirmed effort tiers for the
// configured model from `agy models`.
func (p *provider) EffortCapabilities(ctx context.Context) (harness.EffortCapabilities, error) {
	if strings.TrimSpace(p.model) == "" {
		return harness.EffortCapabilities{}, nil
	}
	cat, err := p.catalog.load(ctx)
	if err != nil {
		return harness.EffortCapabilities{}, err
	}
	res, ok := cat.resolve(p.model)
	if !ok {
		return harness.EffortCapabilities{}, nil
	}
	current := harness.Effort(p.effort)
	if current == "" && res.variantTier != "" {
		current = res.variantTier
	}
	return harness.EffortCapabilities{
		Levels:  cloneLevels(res.levels),
		Current: current,
	}, nil
}

func (p *provider) resolveExecProvider(ctx context.Context) *cliProvider {
	model := strings.TrimSpace(p.model)
	if p.effort == "" || model == "" {
		return &p.cliProvider
	}
	if _, _, hasTierSuffix := splitTier(model); !hasTierSuffix {
		return &p.cliProvider
	}
	cat, err := p.catalog.load(ctx)
	if err != nil {
		return &p.cliProvider
	}
	if res, ok := cat.resolve(model); ok && res.variantTier != "" {
		return &cliProvider{model: res.base, effort: p.effort, parser: p.parser}
	}
	return &p.cliProvider
}

// Run executes the Antigravity CLI, normalizing confirmed tier-suffixed model
// variants when an explicit effort is set.
func (p *provider) Run(ctx context.Context, prompt string, fn func(Event)) error {
	err := harness.Run(ctx, p.resolveExecProvider(ctx), prompt, fn)
	if err != nil && ctx.Err() == nil {
		p.catalog.invalidate()
	}
	return err
}

// Resume continues an existing Antigravity conversation, normalizing confirmed
// tier-suffixed model variants when an explicit effort is set.
func (p *provider) Resume(ctx context.Context, sessionID, prompt string, fn func(Event)) error {
	err := harness.Resume(ctx, p.resolveExecProvider(ctx), sessionID, prompt, fn)
	if err != nil && ctx.Err() == nil {
		p.catalog.invalidate()
	}
	return err
}

// Event is an alias for [harness.Event] so callers importing only this
// package still have access to the type.
type Event = harness.Event
