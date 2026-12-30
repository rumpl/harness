// Package commandcode provides a [harness.Provider] implementation for the
// Command Code CLI agent (binary name: "cmd").
//
// The CLI is driven in non-interactive mode with:
//
//	cmd -p --output-format json --yolo <prompt>
//
// which prints newline-delimited JSON on stdout. See parse.go for the event
// mapping.
package commandcode

import (
	"context"
	"slices"

	"github.com/rumpl/harness"
	"github.com/rumpl/harness/internal/shellquote"
)

// Command-code flag literals. Defined once so each flag name has a single
// occurrence in the source and every builder shares it.
const (
	outputFormat = "json"
	modelFlag    = "--model"
	effortFlag   = "--effort"
	resumeFlag   = "-r"
)

var supportedEfforts = []harness.Effort{
	harness.EffortLow,
	harness.EffortMedium,
	harness.EffortHigh,
	harness.EffortXHigh,
	harness.EffortMax,
}

// Option configures a command-code provider.
type Option func(*provider)

// WithEffort sets the --effort flag (e.g. "low", "medium", "high").
func WithEffort(effort string) Option {
	return func(p *provider) { p.effort = effort }
}

type provider struct {
	model  string
	effort string

	// parser mirrors the sibling providers. Most command-code NDJSON lines are
	// self-describing, but the parser carries the turn count seen on run_end
	// so it can be attached to the following result line's Usage.NumTurns.
	parser *parser
}

// New creates a command-code [harness.Provider] for the given model. An empty
// model lets the CLI pick its own default.
func New(model string, opts ...Option) harness.Provider {
	p := &provider{model: model, parser: &parser{}}
	for _, o := range opts {
		o(p)
	}
	return p
}

func (p *provider) Name() string { return "command-code" }

func (p *provider) PrintCommand(prompt string) string {
	return shellquote.Join(p.PrintArgs(prompt))
}

func (p *provider) ResumeCommand(sessionID, prompt string) string {
	return shellquote.Join(p.ResumeArgs(sessionID, prompt))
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
	argv := []string{"cmd", "-p", "--output-format", outputFormat, "--yolo"}
	if p.model != "" {
		argv = append(argv, modelFlag, p.model)
	}
	if p.effort != "" {
		argv = append(argv, effortFlag, p.effort)
	}
	if sessionID != "" {
		argv = append(argv, resumeFlag, sessionID)
	}
	return append(argv, prompt)
}

func (p *provider) InteractiveArgs(_ string) []string {
	args := []string{"cmd"}
	if p.model != "" {
		args = append(args, modelFlag, p.model)
	}
	return args
}

func (p *provider) ParseStreamLine(line string) []Event {
	return p.parser.parseLine(line)
}

func (p *provider) EffortCapabilities(context.Context) (harness.EffortCapabilities, error) {
	return harness.EffortCapabilities{
		Levels:  slices.Clone(supportedEfforts),
		Current: harness.Effort(p.effort),
	}, nil
}

// Event is an alias for [harness.Event].
type Event = harness.Event
