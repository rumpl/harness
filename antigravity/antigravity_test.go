package antigravity

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/rumpl/harness"
)

func TestName(t *testing.T) {
	p := New("gemini-4-hydrogen-high")
	if p.Name() != "antigravity" {
		t.Errorf("Name() = %q, want %q", p.Name(), "antigravity")
	}
}

func TestPrintCommand(t *testing.T) {
	t.Run("includes model and flags", func(t *testing.T) {
		p := New("gemini-4-hydrogen-high")
		cmd := p.PrintCommand("do something")
		for _, want := range []string{
			"agy",
			"--dangerously-skip-permissions",
			"--output-format stream-json",
			"--model 'gemini-4-hydrogen-high'",
			"-p 'do something'",
		} {
			if !strings.Contains(cmd, want) {
				t.Errorf("PrintCommand missing %q in %q", want, cmd)
			}
		}
	})

	t.Run("shell-escapes prompt", func(t *testing.T) {
		p := New("gemini-4-hydrogen-high")
		cmd := p.PrintCommand("it's a test")
		if !strings.Contains(cmd, "'it'\\''s a test'") {
			t.Errorf("PrintCommand did not escape prompt: %q", cmd)
		}
	})

	t.Run("omits model flag when empty", func(t *testing.T) {
		p := New("")
		cmd := p.PrintCommand("do something")
		if strings.Contains(cmd, "--model") {
			t.Errorf("PrintCommand should not contain --model: %q", cmd)
		}
	})

	t.Run("includes effort when set", func(t *testing.T) {
		for _, e := range []Effort{EffortLow, EffortMedium, EffortHigh, EffortXHigh, EffortMax} {
			p := New("gemini-4-hydrogen-high", WithEffort(e))
			cmd := p.PrintCommand("test")
			if !strings.Contains(cmd, "--effort '"+string(e)+"'") {
				t.Errorf("PrintCommand missing --effort %s: %q", e, cmd)
			}
		}
	})

	t.Run("omits effort when not set", func(t *testing.T) {
		p := New("gemini-4-hydrogen-high")
		cmd := p.PrintCommand("do something")
		if strings.Contains(cmd, "--effort") {
			t.Errorf("PrintCommand should not contain --effort: %q", cmd)
		}
	})

	t.Run("resumes by escaped session ID", func(t *testing.T) {
		p := New("gemini-4-hydrogen-high").(harness.ResumableProvider)
		cmd := p.ResumeCommand("session'id", "follow up")
		if !strings.Contains(cmd, "--resume 'session'\\''id'") {
			t.Fatalf("resume command missing escaped session ID: %q", cmd)
		}
	})
}

func TestPrintAndResumeArgs(t *testing.T) {
	p := New("gemini-4-hydrogen-high", WithEffort(EffortHigh)).(harness.ResumableCommandProvider)

	wantPrint := []string{
		"agy",
		"--dangerously-skip-permissions",
		"--output-format", "stream-json",
		"--model", "gemini-4-hydrogen-high",
		"--effort", "high",
		"-p", "hello",
	}
	if got := p.PrintArgs("hello"); !reflect.DeepEqual(got, wantPrint) {
		t.Errorf("PrintArgs = %v, want %v", got, wantPrint)
	}

	wantResume := []string{
		"agy",
		"--dangerously-skip-permissions",
		"--output-format", "stream-json",
		"--model", "gemini-4-hydrogen-high",
		"--effort", "high",
		"--resume", "conv-123",
		"-p", "follow up",
	}
	if got := p.ResumeArgs("conv-123", "follow up"); !reflect.DeepEqual(got, wantResume) {
		t.Errorf("ResumeArgs = %v, want %v", got, wantResume)
	}
}

func TestInteractiveArgs(t *testing.T) {
	t.Run("includes binary, permissions, model, and effort", func(t *testing.T) {
		p := New("gemini-4-hydrogen-high", WithEffort(EffortMedium))
		args := p.InteractiveArgs("")
		want := []string{"agy", "--dangerously-skip-permissions", "--model", "gemini-4-hydrogen-high", "--effort", "medium"}
		if !reflect.DeepEqual(args, want) {
			t.Errorf("InteractiveArgs = %v, want %v", args, want)
		}
	})

	t.Run("omits empty model and effort", func(t *testing.T) {
		p := New("")
		args := p.InteractiveArgs("")
		if args[0] != "agy" {
			t.Errorf("args[0] = %q, want agy", args[0])
		}
		if slices.Contains(args, "--model") || slices.Contains(args, "--effort") {
			t.Errorf("unexpected flags in %v", args)
		}
	})
}

func TestParseStreamLine(t *testing.T) {
	t.Run("ignores non-JSON and unknown lines", func(t *testing.T) {
		p := New("")
		for _, line := range []string{
			"",
			"not json",
			"[1,2,3]",
			"{bad json",
			`{"event":"unknown"}`,
			`{"event":"init"}`,
			`{"event":"step_update"}`,
			`{"event":"result"}`,
			`{"event":"step_update","step_update":{"step_index":0,"state":"DONE","step_type":"user_input"}}`,
			`{"event":"step_update","step_update":{"step_index":1,"state":"DONE","step_type":"system_message"}}`,
		} {
			if evs := p.ParseStreamLine(line); len(evs) != 0 {
				t.Errorf("ParseStreamLine(%q) = %+v, want empty", line, evs)
			}
		}
	})

	t.Run("init emits EventSessionID", func(t *testing.T) {
		p := New("")
		line := `{"event":"init","conversation_id":"6e6e0b4b-8824-4fce-b8f9-dcb2e27a73e9","init":{"cwd":"/tmp"}}`
		evs := p.ParseStreamLine(line)
		if len(evs) != 1 || evs[0].Type != harness.EventSessionID || evs[0].SessionID != "6e6e0b4b-8824-4fce-b8f9-dcb2e27a73e9" {
			t.Fatalf("got %+v, want EventSessionID", evs)
		}
	})

	t.Run("agent_response emits text and reasoning deltas", func(t *testing.T) {
		p := New("")
		line := `{"event":"step_update","step_update":{"step_index":1,"state":"ACTIVE","step_type":"agent_response","thinking_delta":"hmm","text_delta":"hello"}}`
		evs := p.ParseStreamLine(line)
		want := []harness.Event{
			{Type: harness.EventReasoning, Reasoning: "hmm"},
			{Type: harness.EventText, Text: "hello"},
		}
		if !reflect.DeepEqual(evs, want) {
			t.Fatalf("got %+v, want %+v", evs, want)
		}
	})

	t.Run("tool ACTIVE deduplicates and DONE/ERROR emit tool results", func(t *testing.T) {
		p := New("")

		activeLine := `{"event":"step_update","step_update":{"step_index":2,"state":"ACTIVE","step_type":"tool","tool_name":"read_file","tool_info":{"name":"read_file","parameters":{"Path":"/tmp/go.mod"}}}}`
		evs := p.ParseStreamLine(activeLine)
		wantCall := []harness.Event{{
			Type:     harness.EventToolCall,
			ToolID:   "2",
			ToolName: "read_file",
			ToolArgs: `{"Path":"/tmp/go.mod"}`,
		}}
		if !reflect.DeepEqual(evs, wantCall) {
			t.Fatalf("first ACTIVE = %+v, want %+v", evs, wantCall)
		}

		// A duplicate ACTIVE update for the same step_index is ignored.
		if dup := p.ParseStreamLine(activeLine); len(dup) != 0 {
			t.Fatalf("duplicate ACTIVE = %+v, want empty", dup)
		}

		doneLine := `{"event":"step_update","step_update":{"step_index":2,"state":"DONE","step_type":"tool","tool_name":"read_file","duration_seconds":0.24,"tool_info":{"name":"read_file","parameters":{"Path":"/tmp/go.mod"},"output":"3 lines, 43 bytes"}}}`
		evs = p.ParseStreamLine(doneLine)
		wantResult := []harness.Event{{
			Type:       harness.EventToolResult,
			ToolID:     "2",
			ToolName:   "read_file",
			ToolOutput: "3 lines, 43 bytes",
			ToolError:  false,
		}}
		if !reflect.DeepEqual(evs, wantResult) {
			t.Fatalf("DONE = %+v, want %+v", evs, wantResult)
		}

		errLine := `{"event":"step_update","step_update":{"step_index":3,"state":"ERROR","step_type":"tool","tool_name":"read_file","tool_info":{"name":"read_file","parameters":{"Path":"/nope"},"error":{"type":"TOOL_ERROR","message":"file does not exist"}}}}`
		evs = p.ParseStreamLine(errLine)
		wantErr := []harness.Event{{
			Type:       harness.EventToolResult,
			ToolID:     "3",
			ToolName:   "read_file",
			ToolOutput: "file does not exist",
			ToolError:  true,
		}}
		if !reflect.DeepEqual(evs, wantErr) {
			t.Fatalf("ERROR = %+v, want %+v", evs, wantErr)
		}
	})

	t.Run("result emits EventResult with usage and resets parser state", func(t *testing.T) {
		p := New("")
		// Mark step 2 as emitted, then finish with result.
		p.ParseStreamLine(`{"event":"step_update","step_update":{"step_index":2,"state":"ACTIVE","step_type":"tool","tool_name":"read_file","tool_info":{"name":"read_file","parameters":{}}}}`)

		resLine := `{"event":"result","result":{"conversation_id":"dac3ed46","status":"SUCCESS","response":"hello\n","duration_seconds":2.661025,"num_turns":2,"usage":{"input_tokens":12491,"output_tokens":174,"thinking_tokens":51,"cache_read_tokens":8213,"total_tokens":12665}}}`
		evs := p.ParseStreamLine(resLine)
		want := []harness.Event{{
			Type:   harness.EventResult,
			Result: "hello\n",
			Usage: &harness.Usage{
				InputTokens:          12491,
				OutputTokens:         174,
				CacheReadInputTokens: 8213,
				NumTurns:             2,
				DurationMS:           2661,
			},
		}}
		if !reflect.DeepEqual(evs, want) {
			t.Fatalf("result = %+v, want %+v", evs, want)
		}

		// After reset, step 2 can be emitted again in a subsequent run.
		evs = p.ParseStreamLine(`{"event":"step_update","step_update":{"step_index":2,"state":"ACTIVE","step_type":"tool","tool_name":"read_file","tool_info":{"name":"read_file","parameters":{}}}}`)
		if len(evs) != 1 || evs[0].Type != harness.EventToolCall {
			t.Fatalf("after reset, step 2 = %+v, want EventToolCall", evs)
		}
	})

	t.Run("full recorded stream", func(t *testing.T) {
		lines := []string{
			`{"event":"init","conversation_id":"dac3ed46-d9da-4038-b5d6-46d779eaadb2","init":{"cwd":"/Users/rumpl/hack/harness","permission_mode":"always-proceed"}}`,
			`{"event":"step_update","step_update":{"conversation_id":"dac3ed46-d9da-4038-b5d6-46d779eaadb2","step_index":0,"state":"DONE","step_type":"user_input"}}`,
			`{"event":"step_update","step_update":{"conversation_id":"dac3ed46-d9da-4038-b5d6-46d779eaadb2","step_index":1,"state":"DONE","step_type":"agent_response","duration_seconds":1.428026,"usage":{"input_tokens":10262,"output_tokens":96,"thinking_tokens":37,"cache_read_tokens":0,"total_tokens":10358}}}`,
			`{"event":"step_update","step_update":{"conversation_id":"dac3ed46-d9da-4038-b5d6-46d779eaadb2","step_index":2,"state":"ACTIVE","step_type":"tool","tool_name":"read_file","tool_info":{"name":"read_file","parameters":{"Path":"/Users/rumpl/hack/harness/go.mod"}}}}`,
			`{"event":"step_update","step_update":{"conversation_id":"dac3ed46-d9da-4038-b5d6-46d779eaadb2","step_index":2,"state":"DONE","step_type":"tool","tool_name":"read_file","duration_seconds":0.244389,"tool_info":{"name":"read_file","parameters":{"Path":"/Users/rumpl/hack/harness/go.mod"},"output":"3 lines, 43 bytes"}}}`,
			`{"event":"step_update","step_update":{"conversation_id":"dac3ed46-d9da-4038-b5d6-46d779eaadb2","step_index":3,"state":"ACTIVE","step_type":"agent_response","text_delta":"The module is "}}`,
			`{"event":"step_update","step_update":{"conversation_id":"dac3ed46-d9da-4038-b5d6-46d779eaadb2","step_index":3,"state":"DONE","step_type":"agent_response","text_delta":"github.com/rumpl/harness.\n","duration_seconds":1.194005}}`,
			`{"event":"result","result":{"conversation_id":"dac3ed46-d9da-4038-b5d6-46d779eaadb2","status":"SUCCESS","response":"The module is github.com/rumpl/harness.\n","duration_seconds":2.661025,"num_turns":1,"usage":{"input_tokens":12491,"output_tokens":174,"thinking_tokens":51,"cache_read_tokens":8213,"total_tokens":12665}}}`,
		}

		p := New("")
		var got []harness.Event
		for _, line := range lines {
			got = append(got, p.ParseStreamLine(line)...)
		}

		want := []harness.Event{
			{Type: harness.EventSessionID, SessionID: "dac3ed46-d9da-4038-b5d6-46d779eaadb2"},
			{Type: harness.EventToolCall, ToolID: "2", ToolName: "read_file", ToolArgs: `{"Path":"/Users/rumpl/hack/harness/go.mod"}`},
			{Type: harness.EventToolResult, ToolID: "2", ToolName: "read_file", ToolOutput: "3 lines, 43 bytes", ToolError: false},
			{Type: harness.EventText, Text: "The module is "},
			{Type: harness.EventText, Text: "github.com/rumpl/harness.\n"},
			{
				Type:   harness.EventResult,
				Result: "The module is github.com/rumpl/harness.\n",
				Usage: &harness.Usage{
					InputTokens:          12491,
					OutputTokens:         174,
					CacheReadInputTokens: 8213,
					NumTurns:             1,
					DurationMS:           2661,
				},
			},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got:\n%+v\nwant:\n%+v", got, want)
		}
	})
}
