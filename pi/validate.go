package pi

import (
	"errors"

	"github.com/rumpl/harness"
)

// NewStreamValidator creates independent turn state for each Run or Resume.
func (p *provider) NewStreamValidator() harness.StreamValidator {
	return &turnValidator{}
}

type turnValidator struct {
	lastStopReason string
}

func (v *turnValidator) ValidateStreamLine(line string) error {
	obj, ok := harness.ParseJSON(line)
	if !ok {
		return nil
	}
	if typ, _ := obj["type"].(string); typ != "agent_end" {
		return nil
	}
	if msg := lastAssistantMessage(obj); msg != nil {
		v.lastStopReason, _ = msg["stopReason"].(string)
	}
	return nil
}

func (v *turnValidator) EndStream() error {
	switch v.lastStopReason {
	case "error":
		return errors.New("pi turn failed")
	case "aborted":
		return errors.New("pi turn aborted")
	default:
		return nil
	}
}
