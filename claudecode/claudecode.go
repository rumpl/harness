// Package claudecode provides a [harness.Provider] implementation for the
// Claude Code CLI agent.
package claudecode

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/rumpl/harness"
)

// Effort controls the effort level passed to the Claude Code CLI.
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

var supportedEfforts = []harness.Effort{
	harness.EffortLow,
	harness.EffortMedium,
	harness.EffortHigh,
	harness.EffortXHigh,
	harness.EffortMax,
}

// Option configures a Claude Code provider.
type Option func(*provider)

// WithEffort sets the --effort flag.
func WithEffort(e Effort) Option {
	return func(p *provider) { p.effort = e }
}

type provider struct {
	model  string
	effort Effort
	parser *parser
}

// New creates a Claude Code [harness.Provider] for the given model.
//
// Claude Code expects bare Claude model IDs (for example
// "claude-sonnet-4-6"), but callers may provide Anthropic model IDs in the
// provider/model form used by other CLIs (for example
// "anthropic/claude-sonnet-4-6"). The anthropic/ prefix is stripped before
// invoking the Claude Code CLI.
func New(model string, opts ...Option) harness.Provider {
	p := &provider{model: normalizeModel(model), parser: newParser()}
	for _, o := range opts {
		o(p)
	}
	return p
}

func (p *provider) Name() string { return "claude-code" }

func normalizeModel(model string) string {
	const providerPrefix = "anthropic/"
	return strings.TrimPrefix(model, providerPrefix)
}

func (p *provider) PrintCommand(prompt string) string {
	return p.printCommand("", prompt)
}

func (p *provider) ResumeCommand(sessionID, prompt string) string {
	return p.printCommand(sessionID, prompt)
}

func (p *provider) printCommand(sessionID, prompt string) string {
	modelFlag := ""
	if p.model != "" {
		modelFlag = " --model " + harness.ShellEscape(p.model)
	}
	effortFlag := ""
	if p.effort != "" {
		effortFlag = " --effort " + string(p.effort)
	}
	resumeFlag := ""
	if sessionID != "" {
		resumeFlag = " --resume " + harness.ShellEscape(sessionID)
	}
	return fmt.Sprintf(
		"claude --print --verbose --dangerously-skip-permissions --include-partial-messages --output-format stream-json%s%s%s -p %s",
		modelFlag,
		effortFlag,
		resumeFlag,
		harness.ShellEscape(prompt),
	)
}

// PrintArgs returns the executable and arguments for a fresh turn.
func (p *provider) PrintArgs(prompt string) []string {
	return p.printArgs("", prompt)
}

// ResumeArgs returns the executable and arguments for an existing session.
func (p *provider) ResumeArgs(sessionID, prompt string) []string {
	return p.printArgs(sessionID, prompt)
}

func (p *provider) printArgs(sessionID, prompt string) []string {
	args := []string{"claude", "--print", "--verbose", "--dangerously-skip-permissions", "--include-partial-messages", "--output-format", "stream-json"}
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

func (p *provider) InteractiveArgs(_ string) []string {
	args := []string{"claude", "--dangerously-skip-permissions"}
	if p.model != "" {
		args = append(args, "--model", p.model)
	}
	if p.effort != "" {
		args = append(args, "--effort", string(p.effort))
	}
	return args
}

func (p *provider) ParseStreamLine(line string) []Event {
	if p.parser == nil {
		p.parser = newParser()
	}
	return p.parser.parseLine(line)
}

func (p *provider) EffortCapabilities(context.Context) (harness.EffortCapabilities, error) {
	return harness.EffortCapabilities{
		Levels:  slices.Clone(supportedEfforts),
		Current: harness.Effort(p.effort),
	}, nil
}

// Event is an alias for [harness.Event] so callers importing only this
// package still have access to the type.
type Event = harness.Event
