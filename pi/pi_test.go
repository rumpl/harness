package pi

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/rumpl/harness"
	"github.com/rumpl/harness/internal/testutil"
)

func TestName(t *testing.T) {
	p := New("claude-sonnet-4-6")
	if p.Name() != "pi" {
		t.Errorf("Name() = %q, want %q", p.Name(), "pi")
	}
}

func TestPrintCommand(t *testing.T) {
	t.Run("includes model and flags", func(t *testing.T) {
		p := New("claude-sonnet-4-6")
		cmd := p.PrintCommand("do something")
		for _, want := range []string{"claude-sonnet-4-6", "--mode json", "-p"} {
			if !strings.Contains(cmd, want) {
				t.Errorf("PrintCommand missing %q in %q", want, cmd)
			}
		}
	})

	t.Run("shell-escapes prompt", func(t *testing.T) {
		p := New("claude-sonnet-4-6")
		cmd := p.PrintCommand("it's a test")
		if !strings.Contains(cmd, "'it'\\''s a test'") {
			t.Errorf("PrintCommand did not escape prompt: %q", cmd)
		}
	})

	t.Run("shell-escapes model", func(t *testing.T) {
		p := New("claude-sonnet-4-6")
		cmd := p.PrintCommand("do something")
		if !strings.Contains(cmd, "--model 'claude-sonnet-4-6'") {
			t.Errorf("PrintCommand did not escape model: %q", cmd)
		}
	})

	t.Run("omits model flag when empty", func(t *testing.T) {
		p := New("")
		cmd := p.PrintCommand("do something")
		if strings.Contains(cmd, "--model") {
			t.Errorf("PrintCommand should not contain --model: %q", cmd)
		}
	})

	t.Run("persists fresh sessions and resumes by ID", func(t *testing.T) {
		p := New("claude-sonnet-4-6").(harness.ResumableProvider)
		if cmd := p.PrintCommand("first"); strings.Contains(cmd, "--no-session") {
			t.Fatalf("fresh command disables sessions: %q", cmd)
		}
		cmd := p.ResumeCommand("session'id", "follow up")
		if !strings.Contains(cmd, "--session 'session'\\''id'") {
			t.Fatalf("resume command missing escaped session ID: %q", cmd)
		}
	})
}

func TestInteractiveArgs(t *testing.T) {
	t.Run("includes model", func(t *testing.T) {
		p := New("claude-sonnet-4-6")
		args := p.InteractiveArgs("")
		if args[0] != "pi" {
			t.Errorf("args[0] = %q, want pi", args[0])
		}
		if !slices.Contains(args, "claude-sonnet-4-6") || !slices.Contains(args, "--model") {
			t.Errorf("args missing model: %v", args)
		}
	})

	t.Run("omits model when empty", func(t *testing.T) {
		p := New("")
		args := p.InteractiveArgs("")
		if slices.Contains(args, "--model") {
			t.Errorf("args should not contain model: %v", args)
		}
	})
}

func TestParseStreamLine(t *testing.T) {
	p := New("claude-sonnet-4-6")

	t.Run("extracts session ID", func(t *testing.T) {
		events := p.ParseStreamLine(jsonStr(map[string]any{"type": "session", "id": "pi-session"}))
		testutil.AssertEvents(t, events, []harness.Event{
			{Type: harness.EventSessionID, SessionID: "pi-session"},
		})
	})

	t.Run("extracts text from message_update text_delta", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type": "message_update",
			"assistantMessageEvent": map[string]any{
				"type":         "text_delta",
				"contentIndex": float64(0),
				"delta":        "Hello world",
			},
		})
		events := p.ParseStreamLine(line)
		testutil.AssertEvents(t, events, []harness.Event{
			{Type: harness.EventText, Text: "Hello world"},
		})
	})

	t.Run("skips message_update with non-text_delta event", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type": "message_update",
			"assistantMessageEvent": map[string]any{
				"type": "text_start",
			},
		})
		events := p.ParseStreamLine(line)
		if len(events) != 0 {
			t.Errorf("expected empty events, got %+v", events)
		}
	})

	t.Run("skips message_update without assistantMessageEvent", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type": "message_update",
		})
		events := p.ParseStreamLine(line)
		if len(events) != 0 {
			t.Errorf("expected empty events, got %+v", events)
		}
	})

	t.Run("extracts tool call from tool_execution_start", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type":       "tool_execution_start",
			"toolCallId": "tool-1",
			"toolName":   "bash",
			"args":       map[string]any{"command": "npm test"},
		})
		events := p.ParseStreamLine(line)
		testutil.AssertEvents(t, events, []harness.Event{
			{Type: harness.EventToolCall, ToolID: "tool-1", ToolName: "bash", ToolArgs: `{"command":"npm test"}`},
		})
	})

	t.Run("extracts tool result from tool_execution_end", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type":       "tool_execution_end",
			"toolCallId": "tool-1",
			"toolName":   "bash",
			"result": map[string]any{
				"content": []any{
					map[string]any{"type": "text", "text": "ok\n"},
				},
			},
			"isError": false,
		})
		events := p.ParseStreamLine(line)
		testutil.AssertEvents(t, events, []harness.Event{
			{Type: harness.EventToolResult, ToolID: "tool-1", ToolName: "bash", ToolOutput: "ok\n"},
		})
	})

	t.Run("marks tool result errors", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type":       "tool_execution_end",
			"toolCallId": "tool-2",
			"toolName":   "bash",
			"result": map[string]any{
				"content": []any{
					map[string]any{"type": "text", "text": "boom"},
				},
			},
			"isError": true,
		})
		events := p.ParseStreamLine(line)
		testutil.AssertEvents(t, events, []harness.Event{
			{Type: harness.EventToolResult, ToolID: "tool-2", ToolName: "bash", ToolOutput: "boom", ToolError: true},
		})
	})

	t.Run("extracts unknown tools", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type":     "tool_execution_start",
			"toolName": "UnknownTool",
			"args":     map[string]any{"foo": "bar"},
		})
		events := p.ParseStreamLine(line)
		testutil.AssertEvents(t, events, []harness.Event{
			{Type: harness.EventToolCall, ToolName: "UnknownTool", ToolArgs: `{"foo":"bar"}`},
		})
	})

	t.Run("extracts result from agent_end", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type": "agent_end",
			"messages": []any{
				map[string]any{
					"role": "user",
					"content": []any{
						map[string]any{"type": "text", "text": "Hello"},
					},
				},
				map[string]any{
					"role": "assistant",
					"content": []any{
						map[string]any{"type": "text", "text": "Final answer"},
					},
				},
			},
		})
		events := p.ParseStreamLine(line)
		testutil.AssertEvents(t, events, []harness.Event{
			{Type: harness.EventResult, Result: "Final answer"},
		})
	})

	t.Run("extracts usage from agent_end", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type": "agent_end",
			"messages": []any{
				map[string]any{
					"role": "assistant",
					"content": []any{
						map[string]any{"type": "text", "text": "Done"},
					},
					"usage": map[string]any{
						"input":       float64(100),
						"output":      float64(50),
						"cacheRead":   float64(10),
						"cacheWrite":  float64(5),
						"totalTokens": float64(150),
						"cost": map[string]any{
							"input":      float64(0.003),
							"output":     float64(0.006),
							"cacheRead":  float64(0),
							"cacheWrite": float64(0),
							"total":      float64(0.01),
						},
					},
				},
			},
		})
		events := p.ParseStreamLine(line)
		testutil.AssertEvents(t, events, []harness.Event{
			{
				Type:   harness.EventResult,
				Result: "Done",
				Usage: &harness.Usage{
					InputTokens:          100,
					OutputTokens:         50,
					CacheReadInputTokens: 10,
					TotalCostUSD:         0.01,
				},
			},
		})
	})

	t.Run("returns empty for non-JSON", func(t *testing.T) {
		if events := p.ParseStreamLine("not json"); len(events) != 0 {
			t.Errorf("expected empty, got %+v", events)
		}
		if events := p.ParseStreamLine(""); len(events) != 0 {
			t.Errorf("expected empty, got %+v", events)
		}
	})

	t.Run("returns empty for unrecognized event types", func(t *testing.T) {
		line := jsonStr(map[string]any{"type": "unknown_event"})
		if events := p.ParseStreamLine(line); len(events) != 0 {
			t.Errorf("expected empty, got %+v", events)
		}
	})

	t.Run("returns empty for malformed JSON", func(t *testing.T) {
		if events := p.ParseStreamLine("{bad json"); len(events) != 0 {
			t.Errorf("expected empty, got %+v", events)
		}
	})

	t.Run("handles agent_end with no assistant messages", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type": "agent_end",
			"messages": []any{
				map[string]any{
					"role":    "user",
					"content": []any{map[string]any{"type": "text", "text": "Hello"}},
				},
			},
		})
		if events := p.ParseStreamLine(line); len(events) != 0 {
			t.Errorf("expected empty, got %+v", events)
		}
	})

	t.Run("handles agent_end with missing messages", func(t *testing.T) {
		line := jsonStr(map[string]any{"type": "agent_end"})
		if events := p.ParseStreamLine(line); len(events) != 0 {
			t.Errorf("expected empty, got %+v", events)
		}
	})

	t.Run("skips agent_end with failed stopReason", func(t *testing.T) {
		for _, reason := range []string{"error", "aborted"} {
			line := jsonStr(map[string]any{
				"type": "agent_end",
				"messages": []any{
					map[string]any{
						"role":         "assistant",
						"content":      []any{},
						"stopReason":   reason,
						"errorMessage": "401 invalid api key",
					},
				},
			})
			if events := p.ParseStreamLine(line); len(events) != 0 {
				t.Errorf("stopReason %q: expected empty, got %+v", reason, events)
			}
		}
	})

	t.Run("handles tool_execution_start with missing args", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type":     "tool_execution_start",
			"toolName": "bash",
		})
		testutil.AssertEvents(t, p.ParseStreamLine(line), []harness.Event{{Type: harness.EventToolCall, ToolName: "bash"}})
	})

	t.Run("independent model instances", func(t *testing.T) {
		p1 := New("model-a")
		p2 := New("model-b")
		cmd1 := p1.PrintCommand("test")
		cmd2 := p2.PrintCommand("test")
		if !strings.Contains(cmd1, "model-a") || strings.Contains(cmd1, "model-b") {
			t.Errorf("p1 command contains wrong model: %q", cmd1)
		}
		if !strings.Contains(cmd2, "model-b") || strings.Contains(cmd2, "model-a") {
			t.Errorf("p2 command contains wrong model: %q", cmd2)
		}
	})
}

func TestWithEffortAndCapabilities(t *testing.T) {
	t.Parallel()

	p := New("claude-sonnet-4-6", WithEffort(harness.EffortNone))
	if cmd := p.PrintCommand("go"); !strings.Contains(cmd, "--thinking 'off'") {
		t.Errorf("PrintCommand missing --thinking 'off': %q", cmd)
	}
	if cmd := p.(harness.ResumableProvider).ResumeCommand("s1", "go"); !strings.Contains(cmd, "--thinking 'off'") {
		t.Errorf("ResumeCommand missing --thinking 'off': %q", cmd)
	}
	for name, args := range map[string][]string{
		"PrintArgs":       p.(harness.CommandProvider).PrintArgs("go"),
		"ResumeArgs":      p.(harness.ResumableCommandProvider).ResumeArgs("s1", "go"),
		"InteractiveArgs": p.InteractiveArgs(""),
	} {
		idx := slices.Index(args, "--thinking")
		if idx < 0 || idx+1 >= len(args) || args[idx+1] != "off" {
			t.Errorf("%s missing [--thinking off] in %v", name, args)
		}
	}

	pHigh := New("claude-sonnet-4-6", WithEffort(harness.EffortHigh))
	caps, err := harness.SupportedEffortLevels(t.Context(), pHigh)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []harness.Effort{
		harness.EffortNone,
		harness.EffortMinimal,
		harness.EffortLow,
		harness.EffortMedium,
		harness.EffortHigh,
		harness.EffortXHigh,
		harness.EffortMax,
	}
	if !slices.Equal(caps.Levels, want) || caps.Current != harness.EffortHigh {
		t.Fatalf("got %+v, want levels=%v current=%q", caps, want, harness.EffortHigh)
	}
}

// --- helpers ---

func jsonStr(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
