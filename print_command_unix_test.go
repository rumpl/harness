//go:build !windows

package harness_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/rumpl/harness"
	"github.com/rumpl/harness/antigravity"
	"github.com/rumpl/harness/claudecode"
	"github.com/rumpl/harness/codex"
	"github.com/rumpl/harness/commandcode"
	"github.com/rumpl/harness/dockeragent"
	"github.com/rumpl/harness/opencode"
	"github.com/rumpl/harness/pi"
)

func TestPrintAndResumeCommandSplitToArgs(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "injected")

	hostile := func(label string) string {
		return "- " + label + ` 'single' "double" $(touch ` + marker + `); echo pwned` + "\nline2\n"
	}

	model := hostile("model")
	effort := hostile("effort")
	agent := hostile("agent")
	sessionID := hostile("session")
	prompts := []struct {
		name  string
		value string
	}{
		{name: "hostile", value: hostile("prompt")},
		{name: "empty", value: ""},
	}

	providers := []struct {
		name     string
		binary   string
		provider harness.Provider
	}{
		{
			name:     "antigravity",
			binary:   "agy",
			provider: antigravity.New(model, antigravity.WithEffort(antigravity.Effort(effort))),
		},
		{
			name:     "claudecode",
			binary:   "claude",
			provider: claudecode.New(model, claudecode.WithEffort(claudecode.Effort(effort))),
		},
		{
			name:     "codex",
			binary:   "codex",
			provider: codex.New(model, codex.WithEffort(harness.Effort(effort))),
		},
		{
			name:     "commandcode",
			binary:   "cmd",
			provider: commandcode.New(model, commandcode.WithEffort(effort)),
		},
		{
			name:     "dockeragent",
			binary:   "docker-agent",
			provider: dockeragent.New(model),
		},
		{
			name:     "opencode",
			binary:   "opencode",
			provider: opencode.New(model, opencode.WithAgent(agent), opencode.WithThinking()),
		},
		{
			name:     "pi",
			binary:   "pi",
			provider: pi.New(model, pi.WithEffort(harness.Effort(effort))),
		},
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binDir := filepath.Join(dir, "bin")
	if err := os.Mkdir(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, p := range providers {
		if err := os.Symlink(exe, filepath.Join(binDir, p.binary)); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HARNESS_ARGV_HELPER", "1")

	splitViaShell := func(t *testing.T, cmdStr string) []string {
		t.Helper()
		argsPath := filepath.Join(t.TempDir(), "args.json")
		t.Setenv("HARNESS_ARGS_PATH", argsPath)

		cmd := exec.CommandContext(t.Context(), "sh", "-c", cmdStr)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("sh -c %q failed: %v\noutput: %s", cmdStr, err, out)
		}
		if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("shell injection executed: marker %s exists (err=%v)", marker, err)
		}
		data, err := os.ReadFile(argsPath)
		if err != nil {
			t.Fatalf("read captured args: %v", err)
		}
		var got []string
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatalf("unmarshal captured args: %v", err)
		}
		return got
	}

	for _, tc := range providers {
		rp, ok := tc.provider.(harness.ResumableProvider)
		if !ok {
			t.Fatalf("%s does not implement ResumableProvider", tc.name)
		}
		cp, ok := tc.provider.(harness.ResumableCommandProvider)
		if !ok {
			t.Fatalf("%s does not implement ResumableCommandProvider", tc.name)
		}

		for _, prompt := range prompts {
			t.Run(tc.name+"/print/"+prompt.name, func(t *testing.T) {
				want := cp.PrintArgs(prompt.value)
				got := splitViaShell(t, rp.PrintCommand(prompt.value))
				if !reflect.DeepEqual(got, want) {
					t.Errorf("sh split of PrintCommand mismatch:\ngot:  %q\nwant: %q", got, want)
				}
			})

			t.Run(tc.name+"/resume/"+prompt.name, func(t *testing.T) {
				want := cp.ResumeArgs(sessionID, prompt.value)
				got := splitViaShell(t, rp.ResumeCommand(sessionID, prompt.value))
				if !reflect.DeepEqual(got, want) {
					t.Errorf("sh split of ResumeCommand mismatch:\ngot:  %q\nwant: %q", got, want)
				}
			})
		}
	}
}
