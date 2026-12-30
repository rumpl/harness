// Package shellquote formats command arguments for POSIX shells.
package shellquote

import "strings"

// Join formats args as a POSIX sh command string.
//
// Each non-empty argument consisting solely of ASCII letters, digits, and
// "._/:-" is emitted bare. All other arguments, including empty strings, are
// wrapped in single quotes with embedded single quotes escaped for POSIX sh.
func Join(args []string) string {
	if len(args) == 0 {
		return ""
	}
	var b strings.Builder
	for i, arg := range args {
		if i > 0 {
			b.WriteByte(' ')
		}
		if isSafe(arg) {
			b.WriteString(arg)
			continue
		}
		b.WriteByte('\'')
		b.WriteString(strings.ReplaceAll(arg, "'", "'\\''"))
		b.WriteByte('\'')
	}
	return b.String()
}

func isSafe(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		c := s[i]
		switch {
		case 'a' <= c && c <= 'z':
		case 'A' <= c && c <= 'Z':
		case '0' <= c && c <= '9':
		case c == '.', c == '_', c == '/', c == ':', c == '-':
		default:
			return false
		}
	}
	return true
}
