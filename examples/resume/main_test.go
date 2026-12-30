package main

import (
	"strings"
	"testing"
)

func TestNewProviderCommandCode(t *testing.T) {
	t.Parallel()

	p, err := newProvider("command-code", "deepseek/deepseek-v4.1-flash")
	if err != nil {
		t.Fatalf("newProvider(command-code) error = %v", err)
	}
	if p.Name() != "command-code" {
		t.Fatalf("Name() = %q, want %q", p.Name(), "command-code")
	}
}

func TestNewProviderUnknown(t *testing.T) {
	t.Parallel()

	_, err := newProvider("bogus", "")
	if err == nil {
		t.Fatal("newProvider(bogus) error = nil, want error")
	}
	if !strings.Contains(err.Error(), "command-code") {
		t.Fatalf("error = %q, want choices to include command-code", err.Error())
	}
}
