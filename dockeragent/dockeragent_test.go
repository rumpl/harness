package dockeragent

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/rumpl/harness"
	"github.com/rumpl/harness/internal/testutil"
)

func TestName(t *testing.T) {
	p := New("coder")
	if p.Name() != "docker-agent" {
		t.Errorf("Name() = %q, want %q", p.Name(), "docker-agent")
	}
}

func TestPrintCommand(t *testing.T) {
	t.Run("includes image and --json flag", func(t *testing.T) {
		p := New("coder")
		cmd := p.PrintCommand("do something")
		if !strings.Contains(cmd, "coder") {
			t.Errorf("PrintCommand missing image: %q", cmd)
		}
		if !strings.Contains(cmd, "--json") {
			t.Errorf("PrintCommand missing --json: %q", cmd)
		}
		if !strings.Contains(cmd, "--yolo") {
			t.Errorf("PrintCommand missing --yolo: %q", cmd)
		}
	})

	t.Run("shell-escapes prompt", func(t *testing.T) {
		p := New("coder")
		cmd := p.PrintCommand("it's a test")
		if !strings.Contains(cmd, "'it'\\''s a test'") {
			t.Errorf("PrintCommand did not escape prompt: %q", cmd)
		}
	})

	t.Run("shell-escapes image", func(t *testing.T) {
		p := New("my'image")
		cmd := p.PrintCommand("do something")
		if !strings.Contains(cmd, "'my'\\''image'") {
			t.Errorf("PrintCommand did not escape image: %q", cmd)
		}
	})

	t.Run("resumes by escaped session ID", func(t *testing.T) {
		p := New("coder").(harness.ResumableProvider)
		cmd := p.ResumeCommand("session'id", "follow up")
		if !strings.Contains(cmd, "--session 'session'\\''id'") {
			t.Fatalf("resume command missing escaped session ID: %q", cmd)
		}
	})
}

func TestInteractiveArgs(t *testing.T) {
	p := New("coder")
	args := p.InteractiveArgs("")
	if args[0] != "docker-agent" {
		t.Errorf("args[0] = %q, want docker-agent", args[0])
	}
	if !slices.Contains(args, "coder") || !slices.Contains(args, "--yolo") {
		t.Errorf("args missing image or --yolo: %v", args)
	}
}

func TestParseStreamLine(t *testing.T) {
	p := New("coder")

	t.Run("extracts session ID from stream start", func(t *testing.T) {
		events := p.ParseStreamLine(jsonStr(map[string]any{"type": "stream_started", "session_id": "docker-session"}))
		testutil.AssertEvents(t, events, []harness.Event{
			{Type: harness.EventSessionID, SessionID: "docker-session"},
		})
	})

	t.Run("extracts text from agent_choice", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type":    "agent_choice",
			"content": "Hello world",
		})
		events := p.ParseStreamLine(line)
		testutil.AssertEvents(t, events, []harness.Event{
			{Type: harness.EventText, Text: "Hello world"},
		})
	})

	t.Run("extracts tool call from tool_call", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type": "tool_call",
			"tool_call": map[string]any{
				"id":   "toolu_123",
				"type": "function",
				"function": map[string]any{
					"name":      "shell",
					"arguments": `{"cmd": "ls -l"}`,
				},
			},
		})
		events := p.ParseStreamLine(line)
		testutil.AssertEvents(t, events, []harness.Event{
			{Type: harness.EventToolCall, ToolID: "toolu_123", ToolName: "shell", ToolArgs: `{"cmd": "ls -l"}`},
		})
	})

	t.Run("extracts tool result from tool_call_response", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type":         "tool_call_response",
			"tool_call_id": "toolu_123",
			"response":     "total 8\n",
			"tool_definition": map[string]any{
				"name": "shell",
			},
		})
		events := p.ParseStreamLine(line)
		testutil.AssertEvents(t, events, []harness.Event{
			{
				Type:       harness.EventToolResult,
				ToolID:     "toolu_123",
				ToolName:   "shell",
				ToolOutput: "total 8\n",
			},
		})
	})

	t.Run("falls back to result.output in tool_call_response", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type":         "tool_call_response",
			"tool_call_id": "toolu_456",
			"result": map[string]any{
				"output": "fallback output",
			},
			"tool_definition": map[string]any{
				"name": "read_file",
			},
		})
		events := p.ParseStreamLine(line)
		testutil.AssertEvents(t, events, []harness.Event{
			{
				Type:       harness.EventToolResult,
				ToolID:     "toolu_456",
				ToolName:   "read_file",
				ToolOutput: "fallback output",
			},
		})
	})

	t.Run("marks tool_call_response error from is_error", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type":         "tool_call_response",
			"tool_call_id": "toolu_err1",
			"response":     "command failed",
			"is_error":     true,
			"tool_definition": map[string]any{
				"name": "shell",
			},
		})
		events := p.ParseStreamLine(line)
		testutil.AssertEvents(t, events, []harness.Event{
			{
				Type:       harness.EventToolResult,
				ToolID:     "toolu_err1",
				ToolName:   "shell",
				ToolOutput: "command failed",
				ToolError:  true,
			},
		})
	})

	t.Run("marks tool_call_response error from error", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type":         "tool_call_response",
			"tool_call_id": "toolu_err2",
			"response":     "permission denied",
			"error":        true,
			"tool_definition": map[string]any{
				"name": "shell",
			},
		})
		events := p.ParseStreamLine(line)
		testutil.AssertEvents(t, events, []harness.Event{
			{
				Type:       harness.EventToolResult,
				ToolID:     "toolu_err2",
				ToolName:   "shell",
				ToolOutput: "permission denied",
				ToolError:  true,
			},
		})
	})

	t.Run("extracts usage from token_usage", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type": "token_usage",
			"usage": map[string]any{
				"input_tokens":  float64(3872),
				"output_tokens": float64(54),
				"cost":          0.02071,
				"last_message": map[string]any{
					"input_tokens":        float64(3872),
					"output_tokens":       float64(54),
					"cached_input_tokens": float64(100),
				},
			},
		})
		events := p.ParseStreamLine(line)
		testutil.AssertEvents(t, events, []harness.Event{
			{
				Type: harness.EventResult,
				Usage: &harness.Usage{
					InputTokens:          3872,
					OutputTokens:         54,
					CacheReadInputTokens: 100,
					TotalCostUSD:         0.02071,
				},
			},
		})
	})

	t.Run("returns empty for stream_stopped", func(t *testing.T) {
		line := jsonStr(map[string]any{"type": "stream_stopped"})
		if events := p.ParseStreamLine(line); len(events) != 0 {
			t.Errorf("expected empty, got %+v", events)
		}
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

	t.Run("handles agent_choice with empty content", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type":    "agent_choice",
			"content": "",
		})
		if events := p.ParseStreamLine(line); len(events) != 0 {
			t.Errorf("expected empty, got %+v", events)
		}
	})

	t.Run("handles tool_call with missing function", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type":      "tool_call",
			"tool_call": map[string]any{"id": "toolu_123"},
		})
		if events := p.ParseStreamLine(line); len(events) != 0 {
			t.Errorf("expected empty, got %+v", events)
		}
	})

	t.Run("handles tool_call with empty name", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type": "tool_call",
			"tool_call": map[string]any{
				"function": map[string]any{
					"name":      "",
					"arguments": `{"cmd": "ls"}`,
				},
			},
		})
		if events := p.ParseStreamLine(line); len(events) != 0 {
			t.Errorf("expected empty, got %+v", events)
		}
	})

	t.Run("tool_call preserves raw JSON arguments", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type": "tool_call",
			"tool_call": map[string]any{
				"function": map[string]any{
					"name":      "unknown_tool",
					"arguments": `{"foo": "bar"}`,
				},
			},
		})
		events := p.ParseStreamLine(line)
		testutil.AssertEvents(t, events, []harness.Event{
			{Type: harness.EventToolCall, ToolName: "unknown_tool", ToolArgs: `{"foo": "bar"}`},
		})
	})

	t.Run("handles read_file tool", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type": "tool_call",
			"tool_call": map[string]any{
				"function": map[string]any{
					"name":      "read_file",
					"arguments": `{"path": "/tmp/test.txt"}`,
				},
			},
		})
		events := p.ParseStreamLine(line)
		testutil.AssertEvents(t, events, []harness.Event{
			{Type: harness.EventToolCall, ToolName: "read_file", ToolArgs: `{"path": "/tmp/test.txt"}`},
		})
	})

	t.Run("handles search tool", func(t *testing.T) {
		line := jsonStr(map[string]any{
			"type": "tool_call",
			"tool_call": map[string]any{
				"function": map[string]any{
					"name":      "search",
					"arguments": `{"pattern": "TODO", "path": "."}`,
				},
			},
		})
		events := p.ParseStreamLine(line)
		testutil.AssertEvents(t, events, []harness.Event{
			{Type: harness.EventToolCall, ToolName: "search", ToolArgs: `{"pattern": "TODO", "path": "."}`},
		})
	})

	t.Run("independent image instances", func(t *testing.T) {
		p1 := New("image-a")
		p2 := New("image-b")
		cmd1 := p1.PrintCommand("test")
		cmd2 := p2.PrintCommand("test")
		if !strings.Contains(cmd1, "image-a") || strings.Contains(cmd1, "image-b") {
			t.Errorf("p1 command contains wrong image: %q", cmd1)
		}
		if !strings.Contains(cmd2, "image-b") || strings.Contains(cmd2, "image-a") {
			t.Errorf("p2 command contains wrong image: %q", cmd2)
		}
	})
}

// --- helpers ---

func jsonStr(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
