package shellquote

import "testing"

func TestJoin(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "nil slice",
			args: nil,
			want: "",
		},
		{
			name: "empty slice",
			args: []string{},
			want: "",
		},
		{
			name: "safe flags paths and models",
			args: []string{"claude", "--model", "anthropic/claude-opus-4-6:2025.01_1", "/usr/local/bin/tool"},
			want: "claude --model anthropic/claude-opus-4-6:2025.01_1 /usr/local/bin/tool",
		},
		{
			name: "empty string element",
			args: []string{"claude", "-p", ""},
			want: "claude -p ''",
		},
		{
			name: "spaces",
			args: []string{"claude", "-p", "hello world"},
			want: "claude -p 'hello world'",
		},
		{
			name: "single and double quotes",
			args: []string{"cmd", `it's "fine"`},
			want: `cmd 'it'\''s "fine"'`,
		},
		{
			name: "command substitution and backticks",
			args: []string{"cmd", "$(id)", "`id`"},
			want: "cmd '$(id)' '`id`'",
		},
		{
			name: "shell operators and variables",
			args: []string{"cmd", "a;b", "a&b", "a|b", "$HOME"},
			want: "cmd 'a;b' 'a&b' 'a|b' '$HOME'",
		},
		{
			name: "assignment tilde comment glob backslash",
			args: []string{"FOO=bar", "~root", "#comment", "*.go", `a\b`},
			want: `'FOO=bar' '~root' '#comment' '*.go' 'a\b'`,
		},
		{
			name: "newlines",
			args: []string{"cmd", "line1\nline2\n"},
			want: "cmd 'line1\nline2\n'",
		},
		{
			name: "leading dash with unsafe chars",
			args: []string{"cmd", "-flag; id"},
			want: "cmd '-flag; id'",
		},
		{
			name: "non-ASCII text",
			args: []string{"cmd", "café"},
			want: "cmd 'café'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Join(tt.args); got != tt.want {
				t.Errorf("Join(%q) = %q, want %q", tt.args, got, tt.want)
			}
		})
	}
}
