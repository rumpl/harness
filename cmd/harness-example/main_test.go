package main

import (
	"strings"
	"testing"
)

func TestNewProviderCommandCode(t *testing.T) {
	t.Parallel()

	p, err := newProvider("command-code", "deepseek/deepseek-v4.1-flash", "")
	if err != nil {
		t.Fatalf("newProvider(command-code) error = %v", err)
	}
	if p.Name() != "command-code" {
		t.Fatalf("Name() = %q, want %q", p.Name(), "command-code")
	}
	cmd := p.PrintCommand("x")
	if !strings.HasPrefix(cmd, "cmd ") {
		t.Fatalf("PrintCommand() = %q, want cmd prefix", cmd)
	}
	if !strings.Contains(cmd, "--model 'deepseek/deepseek-v4.1-flash'") {
		t.Fatalf("PrintCommand() = %q, want --model flag", cmd)
	}
}

func TestNewProviderEffort(t *testing.T) {
	t.Parallel()

	tests := []struct {
		provider string
		model    string
		want     string
	}{
		{provider: "claude-code", model: "claude-sonnet-4-6", want: "--effort high"},
		{provider: "codex", model: "gpt-5.4-mini", want: "-c 'model_reasoning_effort=high'"},
		{provider: "pi", model: "claude-sonnet-4-6", want: "--thinking 'high'"},
		{provider: "command-code", model: "deepseek/deepseek-v4.1-flash", want: "--effort 'high'"},
		{provider: "antigravity", model: "gemini-4-hydrogen-high", want: "--effort 'high'"},
	}

	for _, tc := range tests {
		t.Run(tc.provider, func(t *testing.T) {
			t.Parallel()

			p, err := newProvider(tc.provider, tc.model, "high")
			if err != nil {
				t.Fatalf("newProvider(%q, %q, high) error = %v", tc.provider, tc.model, err)
			}
			cmd := p.PrintCommand("x")
			if !strings.Contains(cmd, tc.want) {
				t.Fatalf("PrintCommand() = %q, want substring %q", cmd, tc.want)
			}
		})
	}
}

func TestNewProviderUnsupportedEffort(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"docker-agent", "opencode"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := newProvider(name, "m", "high")
			if err == nil {
				t.Fatalf("newProvider(%q, m, high) error = nil, want error", name)
			}
			if !strings.Contains(err.Error(), "--effort") {
				t.Fatalf("error = %q, want mention of --effort", err.Error())
			}
		})
	}
}

func TestNewProviderUnknown(t *testing.T) {
	t.Parallel()

	_, err := newProvider("bogus", "m", "")
	if err == nil {
		t.Fatal("newProvider(bogus) error = nil, want error")
	}
	if !strings.Contains(err.Error(), "command-code") {
		t.Fatalf("error = %q, want choices to include command-code", err.Error())
	}
}
