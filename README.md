# harness

A Go library for calling different AI coding agent CLIs (Docker Agent, Claude Code, Pi, Codex, opencode, Command Code, Antigravity) through a unified interface. Switch between agents by changing a single line of code.

## Install

```
go get github.com/rumpl/harness
```

## Quick start

```go
package main

import (
	"context"
	"fmt"

	"github.com/rumpl/harness"
	"github.com/rumpl/harness/dockeragent"
)

func main() {
	// Create a provider — swap this line to switch agents.
	p := dockeragent.New("coder")

	var sessionID string
	// Run the agent and handle streaming events.
	harness.Run(context.Background(), p, "Explain goroutines", func(ev harness.Event) {
		switch ev.Type {
		case harness.EventSessionID:
			sessionID = ev.SessionID
		case harness.EventText:
			fmt.Print(ev.Text)
		case harness.EventToolCallStart:
			fmt.Printf("[tool: %s]\n", ev.ToolName)
		case harness.EventToolCallDelta:
			fmt.Print(ev.ToolArgs)
		case harness.EventToolCall:
			fmt.Printf("[tool: %s] %s\n", ev.ToolName, ev.ToolArgs)
		case harness.EventToolResult:
			fmt.Printf("[tool result: %s] %s\n", ev.ToolName, ev.ToolOutput)
		case harness.EventResult:
			fmt.Printf("\nResult: %s\n", ev.Result)
		}
	})

	// Continue the same conversation. This works with every built-in provider.
	harness.Resume(context.Background(), p, sessionID, "Now show an example", func(ev harness.Event) {
		if ev.Type == harness.EventText {
			fmt.Print(ev.Text)
		}
	})
}
```

### Resuming sessions

Every built-in provider persists fresh sessions and emits an `EventSessionID` event. Save its `SessionID`, then pass it to the provider-independent `Resume` function:

```go
var sessionID string
err := harness.Run(ctx, p, "Start the task", func(ev harness.Event) {
	if ev.Type == harness.EventSessionID {
		sessionID = ev.SessionID
	}
})
if err != nil {
	return err
}

return harness.Resume(ctx, p, sessionID, "Continue the task", handleEvent)
```

Save a session ID as soon as it is emitted, even if the first run later fails or is canceled: that ID can still be used to resume. When resuming a known session, callers should avoid replacing its saved ID on failure. The library does not automatically retry failed turns, which may already have changed files or executed tools.

Session data remains owned by each agent CLI, so the resumed process must use the same [working directory](#working-directory) and have access to that CLI's normal session store. Third-party providers can opt in by implementing `harness.ResumableProvider`; providers with a custom streaming transport can additionally implement a matching `Resume` method.

A complete runnable example starts a session, captures its ID, and immediately resumes it:

```bash
go run ./examples/resume -provider claude-code -model claude-sonnet-4-6
```

You can also select another provider:

```bash
go run ./examples/resume -provider codex -model gpt-5.4-mini
go run ./examples/resume -provider pi -model claude-sonnet-4-6
go run ./examples/resume -provider docker-agent -model coder
go run ./examples/resume -provider opencode -model anthropic/claude-sonnet-4-6
go run ./examples/resume -provider command-code -model deepseek/deepseek-v4.1-flash
go run ./examples/resume -provider antigravity -model gemini-4-hydrogen-high
```

### Working directory

The agent CLI runs in the current process's directory. Use `WithWorkingDir` to run it somewhere else, such as a Git worktree, without changing the directory of your own process:

```go
ctx = harness.WithWorkingDir(ctx, "/path/to/worktree")
err := harness.Run(ctx, p, "Fix the failing test", handleEvent)
```

The path must be absolute. Third-party providers with a custom streaming transport must honor `harness.WorkingDir(ctx)` themselves.

### Switching providers

```go
// Docker Agent
p := dockeragent.New("coder")

// Claude Code
p := claudecode.New("claude-sonnet-4-6", claudecode.WithEffort(claudecode.EffortHigh))

// Pi
p := pi.New("claude-sonnet-4-6")

// Codex
p := codex.New("gpt-5.4-mini")

// opencode
p := opencode.New("anthropic/claude-sonnet-4-6")

// Command Code
p := commandcode.New("deepseek/deepseek-v4.1-flash")

// Antigravity
p := antigravity.New("gemini-4-hydrogen-high", antigravity.WithEffort(antigravity.EffortHigh))
```

The rest of your code stays exactly the same — all providers implement `harness.Provider`.

For providers whose CLIs have their own default model, pass an empty model string to omit the model flag entirely (for example, `codex.New("")` emits `codex exec ...` without `-m`).

## Command Code

`commandcode` runs the [Command Code](https://commandcode.ai) CLI (`cmd`) with
`cmd -p --output-format json`, and maps its newline-delimited JSON onto the
library's events: text, reasoning, tool calls and results, the session id, and
token usage.

| Need | `cmd` |
| --- | --- |
| non-interactive run | `-p` |
| machine-readable stream | `--output-format json` |
| session id | `run_start.sessionId` |
| resume | `-r` |
| model / reasoning effort | `--model` / `--effort` |
| no permission prompts | `--yolo` |

```go
p := commandcode.New("deepseek/deepseek-v4.1-flash", commandcode.WithEffort(commandcode.EffortHigh))
```

## Platform support

Built-in providers launch executables directly with argument lists on Linux, macOS, and Windows; `Run` and `Resume` do not require `sh`, Git Bash, or shell interpolation. Install the provider's CLI for your platform and make its executable available on `PATH`. OpenCode's HTTP/SSE transport also launches its server directly.

`PrintCommand` and `ResumeCommand` still return POSIX shell strings for callers that explicitly want them; those strings are not Windows command lines. Third-party providers can implement `CommandProvider` (`PrintArgs`) and `ResumableCommandProvider` (`ResumeArgs`) for shell-free execution. Legacy providers that only supply shell strings still require `sh`.

CI runs native subprocess tests on Linux, macOS, and Windows, including argument preservation, cancellation, and early stdout EOF. Windows cancellation currently terminates only the direct subprocess, not its descendants; inherited stdout is still closed after the bounded drain window.

## Streaming and failures

Command-based providers (Docker Agent, Claude Code, Pi, Codex, Command Code, and Antigravity) accept output lines up to 16 MiB, excluding the newline. Larger lines are rejected immediately, and the subprocess is canceled rather than allowed to block writing unread output. Callbacks are synchronous and must return; time spent in callbacks does not consume the two-second post-exit pipe-drain budget. Reader goroutines are joined before returning.

On Unix, cancellation terminates the entire process group, including tool subprocesses holding stdout open. This is best effort (numeric process-group IDs can be reused by the OS). On other platforms, only the direct subprocess is killed. Stderr is discarded, and Codex validation errors omit raw stream contents to avoid leaking credentials.

Codex runs via `codex exec --json`. Both `Run` and `Resume` require `turn.completed` for success, along with a successful process exit. `turn.failed`, malformed JSON envelopes, missing event types, and EOF before completion are errors. Transient `error` events (such as reconnection warnings) and unknown typed events do not fail an otherwise completed turn. An `EventResult` containing agent text is not itself proof of successful completion; check the returned error. Direct `ParseStreamLine` calls retain their permissive parsing behavior.

OpenCode uses its own HTTP/SSE transport, which already has a 16 MiB line limit.

## The `Provider` interface

```go
type Provider interface {
	Name() string
	PrintCommand(prompt string) string
	InteractiveArgs(prompt string) []string
	ParseStreamLine(line string) []Event
}

type ResumableProvider interface {
 Provider
 ResumeCommand(sessionID, prompt string) string
}

type CommandProvider interface {
 Provider
 PrintArgs(prompt string) []string
}

type ResumableCommandProvider interface {
 CommandProvider
 ResumeArgs(sessionID, prompt string) []string
}

type EffortProvider interface {
 Provider
 EffortCapabilities(ctx context.Context) (EffortCapabilities, error)
}
```

### Reasoning effort

Providers that support reasoning effort implement `EffortProvider` (queried via `harness.SupportedEffortLevels(ctx, p)`):

- `claudecode` (`low`, `medium`, `high`, `xhigh`, `max`)
- `commandcode` (`low`, `medium`, `high`, `xhigh`, `max`)
- `codex` (`low`, `medium`, `high`, `xhigh`, via `codex.WithEffort`)
- `pi` (`none`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max`, via `pi.WithEffort`)
- `antigravity` (discovers per-model tiers via `agy models` with TTL caching, normalizes confirmed tier-suffixed model IDs when `WithEffort` is set, and surfaces structured CLI result errors)

| Method             | Purpose                                                           |
| ------------------ | ----------------------------------------------------------------- |
| `Name()`           | Human-readable identifier (`"docker-agent"`, `"claude-code"`, etc.) |
| `PrintCommand()`   | Shell command for non-interactive mode (`sh -c` safe)             |
| `InteractiveArgs()`| Arg list for interactive mode (first element = binary)            |
| `ParseStreamLine()`| Parse one NDJSON line into `[]Event`                              |
| `ResumeCommand()`  | Build a command that continues a session (optional interface)     |

## Event types

| Type           | Fields set              |
| -------------- | ----------------------- |
| `EventText`    | `Text`                  |
| `EventResult`  | `Result`, `Usage` (opt) |
| `EventToolCallStart` | `ToolID` (opt), `ToolName` |
| `EventToolCallDelta` | `ToolID` (opt), `ToolName` (opt), `ToolArgs` raw delta |
| `EventToolCall`| `ToolID` (opt), `ToolName`, `ToolArgs` |
| `EventToolResult` | `ToolID` (opt), `ToolName` (opt), `ToolOutput`, `ToolError` |
| `EventReasoning` | `Reasoning` |
| `EventSessionID` | `SessionID` |

## Example CLI

```bash
go run ./cmd/harness-example --provider docker-agent --model coder "Hello world"
go run ./cmd/harness-example --provider claude-code --model claude-sonnet-4-6 "Hello world"
go run ./cmd/harness-example --provider pi --model claude-sonnet-4-6 "Hello world"
go run ./cmd/harness-example --provider codex --model gpt-5.4-mini "Hello world"
go run ./cmd/harness-example --provider opencode --model anthropic/claude-sonnet-4-6 "Hello world"
go run ./cmd/harness-example --provider command-code --model deepseek/deepseek-v4.1-flash "Hello world"
go run ./cmd/harness-example --provider antigravity --model gemini-4-hydrogen-high "Hello world"

# Resume a session reported by an earlier run:
go run ./cmd/harness-example --provider codex --model gpt-5.4-mini --resume <session-id> "Continue"

# Just print the command without executing:
go run ./cmd/harness-example --print-cmd --provider docker-agent --model coder "test"
```

## License

MIT
