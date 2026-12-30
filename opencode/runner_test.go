package opencode

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rumpl/harness"
)

func TestMain(m *testing.M) {
	if mode := os.Getenv("HARNESS_FAKE_OPENCODE"); mode != "" {
		serveFakeOpencode(os.Args[len(os.Args)-1], mode)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func serveFakeOpencode(port, mode string) {
	const failure = `{"name":"ProviderAuthError","data":{"message":"bad key"}}`

	prompted := make(chan struct{})
	var promptOnce sync.Once
	signalPrompt := func() { promptOnce.Do(func() { close(prompted) }) }

	mux := http.NewServeMux()
	mux.HandleFunc("GET /global/health", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("POST /session", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"id":"s"}`)
	})
	mux.HandleFunc("GET /session/s", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"id":"s"}`)
	})
	mux.HandleFunc("GET /event", func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).Flush()
		<-prompted
		switch mode {
		case "fail":
			_, _ = io.WriteString(w,
				`data: {"type":"session.error","properties":{"sessionID":"s","error":`+failure+`}}`+"\n\n"+
					`data: {"type":"session.status","properties":{"sessionID":"s","status":{"type":"idle"}}}`+"\n\n")
		case "fail-sse-only":
			_, _ = io.WriteString(w,
				`data: {"type":"session.error","properties":{"error":`+failure+`}}`+"\n\n"+
					`data: {"type":"session.status","properties":{"sessionID":"s","status":{"type":"idle"}}}`+"\n\n")
		case "idle-empty":
			_, _ = io.WriteString(w,
				`data: {"type":"session.status","properties":{"sessionID":"s","status":{"type":"idle"}}}`+"\n\n")
		case "recover":
			_, _ = io.WriteString(w,
				`data: {"type":"session.error","properties":{"error":{"name":"ContextOverflowError","data":{"message":"too long"}}}}`+"\n\n"+
					`data: {"type":"message.part.updated","properties":{"sessionID":"s","part":{"id":"s1","type":"step-start"}}}`+"\n\n"+
					`data: {"type":"message.part.updated","properties":{"sessionID":"s","part":{"id":"p1","type":"text","text":"Compacted summary","time":{"end":1}}}}`+"\n\n"+
					`data: {"type":"message.part.updated","properties":{"sessionID":"s","part":{"id":"f1","type":"step-finish","reason":"stop","tokens":{"input":10,"output":5}}}}`+"\n\n"+
					`data: {"type":"message.part.updated","properties":{"sessionID":"s","part":{"id":"s2","type":"step-start"}}}`+"\n\n"+
					`data: {"type":"message.part.updated","properties":{"sessionID":"s","part":{"id":"p2","type":"text","text":"Recovered","time":{"end":2}}}}`+"\n\n"+
					`data: {"type":"message.part.updated","properties":{"sessionID":"s","part":{"id":"f2","type":"step-finish","reason":"stop","tokens":{"input":20,"output":8}}}}`+"\n\n"+
					`data: {"type":"session.status","properties":{"sessionID":"s","status":{"type":"idle"}}}`+"\n\n")
		}
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	})
	mux.HandleFunc("POST /session/s/message", func(w http.ResponseWriter, _ *http.Request) {
		signalPrompt()
		switch mode {
		case "fail":
			_, _ = io.WriteString(w, `{"info":{"id":"m","sessionID":"s","role":"assistant","error":`+failure+`},"parts":[]}`)
		default:
			_, _ = io.WriteString(w, `{"info":{"id":"m","sessionID":"s","role":"assistant"},"parts":[]}`)
		}
	})

	server := &http.Server{
		Addr:              "127.0.0.1:" + port,
		Handler:           mux,
		ReadHeaderTimeout: time.Second,
	}
	_ = server.ListenAndServe()
}

func installFakeOpencode(t *testing.T, mode string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	name := "opencode"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("HARNESS_FAKE_OPENCODE", mode)
}

func TestRunReturnsWhenTurnFails(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mode   string
		resume bool
	}{
		{name: "run with session.error and info.error", mode: "fail"},
		{name: "resume with session.error and info.error", mode: "fail", resume: true},
		{name: "run with sse-only session.error without sessionID", mode: "fail-sse-only"},
		{name: "resume with sse-only session.error without sessionID", mode: "fail-sse-only", resume: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			installFakeOpencode(t, tc.mode)

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			var err error
			if tc.resume {
				err = harness.Resume(ctx, New("a/b"), "s", "hi", func(harness.Event) {})
			} else {
				err = harness.Run(ctx, New("a/b"), "hi", func(harness.Event) {})
			}
			if err == nil || errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("got %v, want the turn's error before the deadline", err)
			}
			if !strings.Contains(err.Error(), "ProviderAuthError") {
				t.Errorf("error %q should mention ProviderAuthError", err.Error())
			}
			if strings.Contains(err.Error(), "bad key") {
				t.Errorf("error %q should not leak raw provider message", err.Error())
			}
		})
	}
}

func TestRunEndsOnIdleWithoutText(t *testing.T) {
	installFakeOpencode(t, "idle-empty")

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	if err := harness.Run(ctx, New("a/b"), "hi", func(harness.Event) {}); err != nil {
		t.Fatalf("Run returned %v, want nil", err)
	}
}

func TestRunRecoversAfterSessionError(t *testing.T) {
	installFakeOpencode(t, "recover")

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	var results []string
	err := harness.Run(ctx, New("a/b"), "hi", func(ev harness.Event) {
		if ev.Type == harness.EventResult {
			results = append(results, ev.Result)
		}
	})
	if err != nil {
		t.Fatalf("Run returned %v, want nil", err)
	}
	if len(results) != 1 || results[0] != "Recovered" {
		t.Errorf("results = %q, want [Recovered]", results)
	}
}
