package antigravity

import (
	"encoding/json"
	"math"
	"strconv"

	"github.com/rumpl/harness"
)

type parser struct {
	emittedTools map[int]bool
}

func newParser() *parser {
	return &parser{
		emittedTools: make(map[int]bool),
	}
}

type envelope struct {
	Event          string        `json:"event"`
	ConversationID string        `json:"conversation_id"`
	StepUpdate     *stepUpdate   `json:"step_update"`
	Result         *resultDetail `json:"result"`
}

type stepUpdate struct {
	StepIndex     int       `json:"step_index"`
	State         string    `json:"state"`
	StepType      string    `json:"step_type"`
	TextDelta     string    `json:"text_delta"`
	ThinkingDelta string    `json:"thinking_delta"`
	ToolName      string    `json:"tool_name"`
	ToolInfo      *toolInfo `json:"tool_info"`
}

type toolInfo struct {
	Name       string          `json:"name"`
	Parameters json.RawMessage `json:"parameters"`
	Output     string          `json:"output"`
	Error      *toolError      `json:"error"`
}

type toolError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type resultDetail struct {
	Response        string       `json:"response"`
	DurationSeconds float64      `json:"duration_seconds"`
	NumTurns        int          `json:"num_turns"`
	Usage           *usageDetail `json:"usage"`
}

type usageDetail struct {
	InputTokens     int `json:"input_tokens"`
	OutputTokens    int `json:"output_tokens"`
	CacheReadTokens int `json:"cache_read_tokens"`
}

func (p *parser) parseLine(line string) []harness.Event {
	if line == "" || line[0] != '{' {
		return nil
	}

	var env envelope
	if err := json.Unmarshal([]byte(line), &env); err != nil {
		return nil
	}

	switch env.Event {
	case "init":
		if env.ConversationID == "" {
			return nil
		}
		return []harness.Event{{
			Type:      harness.EventSessionID,
			SessionID: env.ConversationID,
		}}
	case "step_update":
		if env.StepUpdate == nil {
			return nil
		}
		return p.parseStepUpdate(env.StepUpdate)
	case "result":
		if env.Result == nil {
			return nil
		}
		return p.parseResult(env.Result)
	}
	return nil
}

func (p *parser) parseStepUpdate(su *stepUpdate) []harness.Event {
	switch su.StepType {
	case "agent_response":
		var events []harness.Event
		if su.ThinkingDelta != "" {
			events = append(events, harness.Event{
				Type:      harness.EventReasoning,
				Reasoning: su.ThinkingDelta,
			})
		}
		if su.TextDelta != "" {
			events = append(events, harness.Event{
				Type: harness.EventText,
				Text: su.TextDelta,
			})
		}
		return events
	case "tool":
		return p.parseToolStep(su)
	}
	return nil
}

func (p *parser) parseToolStep(su *stepUpdate) []harness.Event {
	name := su.ToolName
	if name == "" && su.ToolInfo != nil {
		name = su.ToolInfo.Name
	}
	id := strconv.Itoa(su.StepIndex)

	switch su.State {
	case "ACTIVE":
		if name == "" || p.emittedTools[su.StepIndex] {
			return nil
		}
		p.emittedTools[su.StepIndex] = true
		var rawParams json.RawMessage
		if su.ToolInfo != nil {
			rawParams = su.ToolInfo.Parameters
		}
		return []harness.Event{{
			Type:     harness.EventToolCall,
			ToolID:   id,
			ToolName: name,
			ToolArgs: jsonObjectString(rawParams),
		}}
	case "DONE", "ERROR":
		delete(p.emittedTools, su.StepIndex)
		isError := su.State == "ERROR"
		var output string
		if su.ToolInfo != nil {
			output = su.ToolInfo.Output
			if su.ToolInfo.Error != nil && su.ToolInfo.Error.Message != "" {
				isError = true
				if output == "" {
					output = su.ToolInfo.Error.Message
				}
			}
		}
		return []harness.Event{{
			Type:       harness.EventToolResult,
			ToolID:     id,
			ToolName:   name,
			ToolOutput: output,
			ToolError:  isError,
		}}
	}
	return nil
}

func (p *parser) parseResult(r *resultDetail) []harness.Event {
	var usage *harness.Usage
	if r.Usage != nil {
		usage = &harness.Usage{
			InputTokens:          r.Usage.InputTokens,
			OutputTokens:         r.Usage.OutputTokens,
			CacheReadInputTokens: r.Usage.CacheReadTokens,
			NumTurns:             r.NumTurns,
			DurationMS:           int(math.Round(r.DurationSeconds * 1000)),
		}
	}
	p.reset()
	return []harness.Event{{
		Type:   harness.EventResult,
		Result: r.Response,
		Usage:  usage,
	}}
}

func (p *parser) reset() {
	clear(p.emittedTools)
}

func jsonObjectString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var input map[string]any
	if err := json.Unmarshal(raw, &input); err != nil || input == nil {
		return ""
	}
	b, err := json.Marshal(input)
	if err != nil {
		return ""
	}
	return string(b)
}
