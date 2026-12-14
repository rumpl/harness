// Package codex provides a [harness.Provider] implementation for the OpenAI
// Codex CLI agent.
package codex

import (
	"context"
	"fmt"
	"slices"

	"github.com/rumpl/harness"
)

var supportedEfforts = []harness.Effort{
	harness.EffortLow,
	harness.EffortMedium,
	harness.EffortHigh,
	harness.EffortXHigh,
}

// Option configures a Codex provider.
type Option func(*provider)

// WithEffort sets the reasoning effort override (-c model_reasoning_effort=<effort>).
func WithEffort(e harness.Effort) Option {
	return func(p *provider) { p.effort = e }
}

type provider struct {
	model  string
	effort harness.Effort
}

// New creates a Codex [harness.Provider] for the given model.
func New(model string, opts ...Option) harness.Provider {
	p := &provider{model: model}
	for _, o := range opts {
		o(p)
	}
	return p
}

func (p *provider) Name() string { return "codex" }

func (p *provider) PrintCommand(prompt string) string {
	return p.printCommand("", prompt)
}

func (p *provider) ResumeCommand(sessionID, prompt string) string {
	return p.printCommand(sessionID, prompt)
}

func (p *provider) printCommand(sessionID, prompt string) string {
	modelFlag := ""
	if p.model != "" {
		modelFlag = " -m " + harness.ShellEscape(p.model)
	}
	effortFlag := ""
	if p.effort != "" {
		effortFlag = " -c " + harness.ShellEscape("model_reasoning_effort="+string(p.effort))
	}
	verb := "codex exec"
	if sessionID != "" {
		verb += " resume " + harness.ShellEscape(sessionID)
	}
	return fmt.Sprintf(
		"%s --json --dangerously-bypass-approvals-and-sandbox%s%s %s",
		verb,
		modelFlag,
		effortFlag,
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
	args := []string{"codex", "exec"}
	if sessionID != "" {
		args = append(args, "resume", sessionID)
	}
	args = append(args, "--json", "--dangerously-bypass-approvals-and-sandbox")
	if p.model != "" {
		args = append(args, "-m", p.model)
	}
	if p.effort != "" {
		args = append(args, "-c", "model_reasoning_effort="+string(p.effort))
	}
	return append(args, prompt)
}

func (p *provider) InteractiveArgs(_ string) []string {
	args := []string{"codex"}
	if p.model != "" {
		args = append(args, "--model", p.model)
	}
	if p.effort != "" {
		args = append(args, "-c", "model_reasoning_effort="+string(p.effort))
	}
	return args
}

func (p *provider) ParseStreamLine(line string) []Event {
	return parseStreamLine(line)
}

func (p *provider) EffortCapabilities(context.Context) (harness.EffortCapabilities, error) {
	return harness.EffortCapabilities{
		Levels:  slices.Clone(supportedEfforts),
		Current: p.effort,
	}, nil
}

// Event is an alias for [harness.Event].
type Event = harness.Event
