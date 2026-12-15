// Package pi provides a [harness.Provider] implementation for the Pi CLI agent.
package pi

import (
	"context"
	"fmt"
	"slices"

	"github.com/rumpl/harness"
)

var supportedEfforts = []harness.Effort{
	harness.EffortNone,
	harness.EffortMinimal,
	harness.EffortLow,
	harness.EffortMedium,
	harness.EffortHigh,
	harness.EffortXHigh,
	harness.EffortMax,
}

// Option configures a Pi provider.
type Option func(*provider)

// WithEffort sets the --thinking flag.
func WithEffort(e harness.Effort) Option {
	return func(p *provider) { p.effort = e }
}

type provider struct {
	model  string
	effort harness.Effort
}

// New creates a Pi [harness.Provider] for the given model.
func New(model string, opts ...Option) harness.Provider {
	p := &provider{model: model}
	for _, o := range opts {
		o(p)
	}
	return p
}

func (p *provider) Name() string { return "pi" }

func (p *provider) PrintCommand(prompt string) string {
	return p.printCommand("", prompt)
}

func (p *provider) ResumeCommand(sessionID, prompt string) string {
	return p.printCommand(sessionID, prompt)
}

func thinkingArg(e harness.Effort) string {
	if e == harness.EffortNone {
		return "off"
	}
	return string(e)
}

func (p *provider) printCommand(sessionID, prompt string) string {
	modelFlag := ""
	if p.model != "" {
		modelFlag = " --model " + harness.ShellEscape(p.model)
	}
	thinkingFlag := ""
	if p.effort != "" {
		thinkingFlag = " --thinking " + harness.ShellEscape(thinkingArg(p.effort))
	}
	sessionFlag := ""
	if sessionID != "" {
		sessionFlag = " --session " + harness.ShellEscape(sessionID)
	}
	// Pi saves print-mode sessions by default. Fresh runs must remain
	// persistent so the session ID emitted by the JSON stream can be resumed.
	return fmt.Sprintf(
		"pi -p --mode json%s%s%s %s",
		modelFlag,
		thinkingFlag,
		sessionFlag,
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
	// Print-mode sessions are persistent by default so they can be resumed.
	args := []string{"pi", "-p", "--mode", "json"}
	if p.model != "" {
		args = append(args, "--model", p.model)
	}
	if p.effort != "" {
		args = append(args, "--thinking", thinkingArg(p.effort))
	}
	if sessionID != "" {
		args = append(args, "--session", sessionID)
	}
	return append(args, prompt)
}

func (p *provider) InteractiveArgs(_ string) []string {
	args := []string{"pi"}
	if p.model != "" {
		args = append(args, "--model", p.model)
	}
	if p.effort != "" {
		args = append(args, "--thinking", thinkingArg(p.effort))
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
