package antigravity

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/rumpl/harness"
)

// NewStreamValidator returns a validator that surfaces Antigravity structured
// result errors without exposing untrusted stream contents, and resets any
// prior turn parser state.
func (p *cliProvider) NewStreamValidator() harness.StreamValidator {
	if p.parser != nil {
		p.parser.reset()
	}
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
	return classifyResultError(env.Result.Error)
}

func (v *resultValidator) EndStream() error {
	return nil
}

func classifyResultError(msg string) error {
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "conflicts with --effort"):
		return errors.New("antigravity: model conflicts with --effort")
	case strings.Contains(lower, "unsupported effort"), strings.Contains(lower, "invalid effort"):
		return errors.New("antigravity: unsupported effort level")
	case strings.Contains(lower, "invalid model"):
		return errors.New("antigravity: invalid model selection")
	default:
		return errors.New("antigravity turn failed")
	}
}
