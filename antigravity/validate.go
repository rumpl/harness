package antigravity

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode"

	"github.com/rumpl/harness"
)

const maxErrorRunes = 256

// NewStreamValidator returns a validator that surfaces Antigravity structured
// result errors while discarding raw non-result output.
func (p *cliProvider) NewStreamValidator() harness.StreamValidator {
	return &resultValidator{}
}

type resultValidator struct{}

func (v *resultValidator) ValidateStreamLine(line string) error {
	if line == "" || line[0] != '{' {
		return nil
	}
	var env struct {
		Event  string `json:"event"`
		Result *struct {
			Status string `json:"status"`
			Error  string `json:"error"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(line), &env); err != nil {
		return nil
	}
	if env.Event != "result" || env.Result == nil || !strings.EqualFold(env.Result.Status, "ERROR") {
		return nil
	}
	if msg := sanitizeErrorMessage(env.Result.Error); msg != "" {
		return errors.New("antigravity: " + msg)
	}
	return errors.New("antigravity turn failed")
}

func (v *resultValidator) EndStream() error {
	return nil
}

func sanitizeErrorMessage(msg string) string {
	var b strings.Builder
	b.Grow(min(len(msg), maxErrorRunes))
	runes := 0
	prevSpace := false
	for _, r := range strings.TrimSpace(msg) {
		if unicode.IsControl(r) {
			r = ' '
		}
		if unicode.IsSpace(r) {
			if prevSpace {
				continue
			}
			prevSpace = true
			r = ' '
		} else {
			prevSpace = false
		}
		if runes >= maxErrorRunes {
			break
		}
		b.WriteRune(r)
		runes++
	}
	return strings.TrimSpace(b.String())
}
