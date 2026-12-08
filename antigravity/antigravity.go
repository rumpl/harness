// Package antigravity provides a [harness.Provider] implementation for the
// Antigravity CLI agent (binary name: "agy").
package antigravity

import (
	"fmt"

	"github.com/rumpl/harness"
)

// Effort controls the reasoning effort level passed to the Antigravity CLI.
type Effort string

const (
	EffortLow    Effort = "low"
	EffortMedium Effort = "medium"
	EffortHigh   Effort = "high"
	EffortXHigh  Effort = "xhigh"
	EffortMax    Effort = "max"
)

// Option configures an Antigravity provider.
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

// New creates an Antigravity [harness.Provider] for the given model. An empty
// model lets the CLI pick its own default.
func New(model string, opts ...Option) harness.Provider {
	p := &provider{model: model, parser: newParser()}
	for _, o := range opts {
		o(p)
	}
	return p
}

func (p *provider) Name() string { return "antigravity" }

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
func (p *provider) PrintArgs(prompt string) []string {
	return p.printArgs("", prompt)
}

// ResumeArgs returns the executable and arguments for an existing session.
func (p *provider) ResumeArgs(sessionID, prompt string) []string {
	return p.printArgs(sessionID, prompt)
}

func (p *provider) printArgs(sessionID, prompt string) []string {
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

func (p *provider) InteractiveArgs(_ string) []string {
	args := []string{"agy", "--dangerously-skip-permissions"}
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

// Event is an alias for [harness.Event] so callers importing only this
// package still have access to the type.
type Event = harness.Event
