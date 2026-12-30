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
	"strings"

	"github.com/rumpl/harness"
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
	return p.printCommand("", prompt)
}

func (p *provider) ResumeCommand(sessionID, prompt string) string {
	return p.printCommand(sessionID, prompt)
}

// printCommand renders the shell command string from the same flag builder as
// [provider.args], so there is exactly one place that decides which flags are
// present. Only the package's own literals stay bare; every caller-supplied
// value (model, effort, session id, prompt) is shell-escaped regardless of its
// contents.
func (p *provider) printCommand(sessionID, prompt string) string {
	return strings.Join(p.formatArgs(sessionID, prompt, harness.ShellEscape), " ")
}

// args builds the full argv for one turn from [provider.formatArgs] without
// shell escaping.
func (p *provider) args(sessionID, prompt string) []string {
	return p.formatArgs(sessionID, prompt, func(s string) string { return s })
}

// formatArgs is the single source of truth for the command-code flag list: the
// fixed prefix (executable, -p, --output-format with its json value, --yolo),
// then the model and effort flags when set, then the resume flag when set,
// then the prompt. Package literals are emitted verbatim; caller-supplied
// values are passed through escape.
func (p *provider) formatArgs(sessionID, prompt string, escape func(string) string) []string {
	argv := []string{"cmd", "-p", "--output-format", outputFormat, "--yolo"}
	if p.model != "" {
		argv = append(argv, modelFlag, escape(p.model))
	}
	if p.effort != "" {
		argv = append(argv, effortFlag, escape(p.effort))
	}
	if sessionID != "" {
		argv = append(argv, resumeFlag, escape(sessionID))
	}
	return append(argv, escape(prompt))
}

// PrintArgs returns the executable and arguments for a fresh turn.
func (p *provider) PrintArgs(prompt string) []string {
	return p.args("", prompt)
}

// ResumeArgs returns the executable and arguments for an existing session.
func (p *provider) ResumeArgs(sessionID, prompt string) []string {
	return p.args(sessionID, prompt)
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
