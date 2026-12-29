package harness_test

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rumpl/harness"
	"github.com/rumpl/harness/codex"
	"github.com/rumpl/harness/opencode"
)

// serveOpenCode stands in for "opencode serve": it answers one turn and records
// the directory the client asks for.
func serveOpenCode() {
	flags := flag.NewFlagSet("serve", flag.ExitOnError)
	host := flags.String("hostname", "", "")
	port := flags.String("port", "", "")
	_ = flags.Parse(os.Args[2:])

	mux := http.NewServeMux()
	mux.HandleFunc("GET /global/health", func(http.ResponseWriter, *http.Request) {})
	session := func(w http.ResponseWriter, r *http.Request) {
		if os.WriteFile(os.Getenv("HARNESS_ARGS_PATH"), []byte(r.URL.Query().Get("directory")), 0o600) != nil {
			os.Exit(3)
		}
		_, _ = fmt.Fprint(w, `{"id":"thread"}`)
	}
	mux.HandleFunc("POST /session", session)
	mux.HandleFunc("GET /session/thread", session)
	mux.HandleFunc("POST /session/thread/message", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("GET /event", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `data: {"type":"message.part.delta","properties":{"sessionID":"thread","partID":"p","field":"text","delta":"done"}}

data: {"type":"session.status","properties":{"sessionID":"thread","status":"idle"}}

`)
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	})
	_ = http.ListenAndServe(*host+":"+*port, mux)
	os.Exit(3)
}

// The command-based providers share one code path; OpenCode has its own.
var workingDirProviders = []struct {
	binary, output string
	provider       harness.Provider
}{
	{"codex", "{\"type\":\"turn.completed\"}\n", codex.New("model")},
	{"opencode", "", opencode.New("provider/model")},
}

func runAndResume(t *testing.T, p harness.Provider, dir string) []func() error {
	t.Helper()
	ctx := harness.WithWorkingDir(t.Context(), dir)
	ignore := func(harness.Event) {}
	return []func() error{
		func() error { return harness.Run(ctx, p, "prompt", ignore) },
		func() error { return harness.Resume(ctx, p, "thread", "prompt", ignore) },
	}
}

func TestWorkingDir(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.MkdirAll(filepath.Join(target, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	dirs := map[string]string{"": root, target: target}
	// "link/.." is the parent of the link's target, not the link's own directory.
	if err := os.Symlink(filepath.Join(target, "sub"), filepath.Join(root, "link")); err == nil {
		dirs[root+"/link/.."] = target
	}

	for _, tt := range workingDirProviders {
		t.Run(tt.provider.Name(), func(t *testing.T) {
			argsPath := nativeCLI(t, tt.binary, tt.output)
			cwdPath := filepath.Join(t.TempDir(), "cwd")
			t.Setenv("HARNESS_CWD_PATH", cwdPath)
			for dir, want := range dirs {
				for _, run := range runAndResume(t, tt.provider, dir) {
					if err := run(); err != nil {
						t.Fatal(err)
					}
					assertSameDir(t, cwdPath, want)
					if tt.binary == "opencode" {
						assertSameDir(t, argsPath, want)
					}
				}
			}
		})
	}
}

func assertSameDir(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	gotInfo, err := os.Stat(string(got))
	if err != nil {
		t.Fatal(err)
	}
	wantInfo, err := os.Stat(want)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(gotInfo, wantInfo) {
		t.Fatalf("ran in %q, want %q", got, want)
	}
}

func TestInvalidWorkingDirStartsNothing(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range workingDirProviders {
		nativeCLI(t, tt.binary, tt.output)
		cwdPath := filepath.Join(t.TempDir(), "cwd")
		t.Setenv("HARNESS_CWD_PATH", cwdPath)
		for _, dir := range []string{".", file, filepath.Join(filepath.Dir(file), "missing")} {
			for _, run := range runAndResume(t, tt.provider, dir) {
				if err := run(); err == nil || !strings.HasPrefix(err.Error(), "working directory: ") {
					t.Fatalf("%s: error = %v", dir, err)
				}
			}
		}
		if _, err := os.Stat(cwdPath); !errors.Is(err, fs.ErrNotExist) {
			t.Fatal("the CLI was started")
		}
	}
}
