package pi

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rumpl/harness"
)

const fakePiEnv = "HARNESS_FAKE_PI"

func TestMain(m *testing.M) {
	if out := os.Getenv(fakePiEnv); out != "" {
		_, _ = os.Stdout.WriteString(out)
		os.Exit(0) // pi --mode json exits 0 even when the turn failed
	}
	os.Exit(m.Run())
}

func installFakePi(t *testing.T, stream string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	name := "pi"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv(fakePiEnv, stream)
}

func TestRunReportsFailedTurn(t *testing.T) {
	const secretErr = "401 invalid api key"
	reasons := []string{"error", "aborted"}

	for _, reason := range reasons {
		stream := `{"type":"session","id":"s"}` + "\n" +
			`{"type":"agent_end","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]},{"role":"assistant","content":[],"stopReason":"` + reason + `","errorMessage":"` + secretErr + `","usage":{"input":0,"output":0}}],"willRetry":false}` + "\n"

		t.Run("Run/"+reason, func(t *testing.T) {
			installFakePi(t, stream)
			var events []harness.Event
			err := harness.Run(t.Context(), New("m"), "hi", func(ev harness.Event) {
				events = append(events, ev)
			})
			if err == nil {
				t.Fatalf("Run reported success for stopReason %q; events: %+v", reason, events)
			}
			if strings.Contains(err.Error(), secretErr) {
				t.Errorf("error leaked stream errorMessage: %v", err)
			}
			if len(events) != 1 || events[0].Type != harness.EventSessionID || events[0].SessionID != "s" {
				t.Errorf("unexpected events: %+v", events)
			}
		})

		t.Run("Resume/"+reason, func(t *testing.T) {
			installFakePi(t, stream)
			var events []harness.Event
			err := harness.Resume(t.Context(), New("m"), "s", "hi", func(ev harness.Event) {
				events = append(events, ev)
			})
			if err == nil {
				t.Fatalf("Resume reported success for stopReason %q; events: %+v", reason, events)
			}
			if strings.Contains(err.Error(), secretErr) {
				t.Errorf("error leaked stream errorMessage: %v", err)
			}
			if len(events) != 1 || events[0].Type != harness.EventSessionID || events[0].SessionID != "s" {
				t.Errorf("unexpected events: %+v", events)
			}
		})
	}
}

func TestRunRetryAfterFailedAgentEnd(t *testing.T) {
	stream := `{"type":"session","id":"s"}` + "\n" +
		`{"type":"agent_end","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]},{"role":"assistant","content":[],"stopReason":"error","errorMessage":"429 rate limited"}],"willRetry":true}` + "\n" +
		`{"type":"agent_end","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]},{"role":"assistant","content":[{"type":"text","text":"ok"}],"stopReason":"stop"}]}` + "\n"

	installFakePi(t, stream)
	var events []harness.Event
	if err := harness.Run(t.Context(), New("m"), "hi", func(ev harness.Event) {
		events = append(events, ev)
	}); err != nil {
		t.Fatalf("Run failed after retry succeeded: %v", err)
	}
	assertEqual(t, events, []harness.Event{
		{Type: harness.EventSessionID, SessionID: "s"},
		{Type: harness.EventResult, Result: "ok"},
	})
}

func TestValidationStateFreshPerRun(t *testing.T) {
	p := New("m")

	failedStream := `{"type":"session","id":"s"}` + "\n" +
		`{"type":"agent_end","messages":[{"role":"assistant","content":[],"stopReason":"error","errorMessage":"boom"}]}` + "\n"
	installFakePi(t, failedStream)
	if err := harness.Run(t.Context(), p, "hi", func(harness.Event) {}); err == nil {
		t.Fatal("first Run reported success for failed turn")
	}

	// A subsequent invocation on the same provider must start with clean state,
	// even if its stream contains no agent_end to overwrite the previous stopReason.
	t.Setenv(fakePiEnv, `{"type":"session","id":"s"}`+"\n")
	if err := harness.Resume(t.Context(), p, "s", "hi", func(harness.Event) {}); err != nil {
		t.Fatalf("Resume with fresh stream failed with stale state: %v", err)
	}

	okStream := `{"type":"session","id":"s"}` + "\n" +
		`{"type":"agent_end","messages":[{"role":"assistant","content":[{"type":"text","text":"done"}],"stopReason":"stop"}]}` + "\n"
	t.Setenv(fakePiEnv, okStream)
	if err := harness.Resume(t.Context(), p, "s", "hi", func(harness.Event) {}); err != nil {
		t.Fatalf("Resume with successful agent_end failed: %v", err)
	}
}
