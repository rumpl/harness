package opencode

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/rumpl/harness"
)

// parser carries state across lines so we can emit a final EventResult
// (carrying the accumulated assistant text and token usage) when opencode
// reports that the final step finished.
//
// opencode's JSON stream has changed across releases. We support both the
// current run output seen in opencode 1.15.x:
//   - {"type":"text","part":{"type":"text","text":"...","time":{"end":...}}}
//   - {"type":"tool_use","part":{"type":"tool","tool":"bash","state":{...}}}
//   - {"type":"step_finish","part":{"reason":"stop","tokens":{...},"cost":...}}
//
// and the server event stream shape used for true token streaming:
//   - {"type":"message.part.updated","properties":{"part":{...}}}
//   - {"type":"message.part.delta","properties":{"partID":"...","field":"text","delta":"..."}}
//   - {"type":"session.status","properties":{"status":{"type":"idle"}}}
//   - {"type":"session.error","properties":{"error":{"name":"..."}}}
type parser struct {
	lastText      string
	usage         harness.Usage
	haveUsage     bool
	startedAt     int
	partTypes     map[string]string
	streamedParts map[string]bool
	sessionErr    error
}

type lineResult struct {
	events []harness.Event
	idle   bool
	err    error
}

func (p *parser) parseLine(line string) []harness.Event {
	return p.parseEvent(line).events
}

func (p *parser) parseEvent(line string) lineResult {
	obj, ok := harness.ParseJSON(line)
	if !ok {
		return lineResult{}
	}

	typ, _ := obj["type"].(string)
	switch typ {
	case "message.part.updated":
		return lineResult{events: p.parsePartUpdated(obj)}
	case "message.part.delta":
		return lineResult{events: p.parsePartDelta(obj)}
	case "session.error":
		p.recordSessionError(obj)
		return lineResult{}
	case "session.status":
		return p.parseSessionStatus(obj)
	case "step_start":
		events := p.parseStepStart(obj)
		sessionID, _ := obj["sessionID"].(string)
		if sessionID == "" {
			return lineResult{events: events}
		}
		return lineResult{events: append([]harness.Event{{Type: harness.EventSessionID, SessionID: sessionID}}, events...)}
	case "step_finish":
		return lineResult{events: p.parseStepFinish(obj)}
	case "text":
		part, ok := eventPart(obj)
		if !ok {
			return lineResult{}
		}
		return lineResult{events: p.parseTextPart(part)}
	case "reasoning":
		part, ok := eventPart(obj)
		if !ok {
			return lineResult{}
		}
		return lineResult{events: p.parseReasoningPart(part)}
	case "tool_use", "tool":
		part, ok := eventPart(obj)
		if !ok {
			return lineResult{}
		}
		events := parseToolPart(part)
		if len(events) > 0 {
			p.sessionErr = nil
		}
		return lineResult{events: events}
	case "usage":
		return lineResult{events: p.parseUsageEvent(obj)}
	}
	return lineResult{}
}

func (p *parser) parsePartUpdated(obj map[string]any) []harness.Event {
	part, ok := eventPart(obj)
	if !ok {
		return nil
	}

	p.rememberPart(part)

	partType, _ := part["type"].(string)
	switch partType {
	case "text":
		return p.parseTextPart(part)
	case "reasoning":
		return p.parseReasoningPart(part)
	case "tool":
		events := parseToolPart(part)
		if len(events) > 0 {
			p.sessionErr = nil
		}
		return events
	case "step-start":
		return p.startStep(eventTimestamp(obj))
	case "step-finish":
		return p.finishStep(part, eventTimestamp(obj))
	}
	return nil
}

// parseTextPart emits an EventText only when the text part is final
// (has a non-zero time.end), matching how opencode renders assistant
// messages. It also records the text so it can be re-emitted as the
// final EventResult when the step/session completes.
func (p *parser) parseTextPart(part map[string]any) []harness.Event {
	if !hasTimeEnd(part) {
		return nil
	}
	text, ok := part["text"].(string)
	if !ok || text == "" {
		return nil
	}
	if p.wasStreamed(part) {
		return nil
	}
	p.sessionErr = nil
	p.lastText += text
	return []harness.Event{{Type: harness.EventText, Text: text}}
}

func (p *parser) parseReasoningPart(part map[string]any) []harness.Event {
	if !hasTimeEnd(part) {
		return nil
	}
	text, ok := part["text"].(string)
	if !ok || text == "" {
		return nil
	}
	if p.wasStreamed(part) {
		return nil
	}
	p.sessionErr = nil
	return []harness.Event{{Type: harness.EventReasoning, Reasoning: text}}
}

func (p *parser) parsePartDelta(obj map[string]any) []harness.Event {
	props, ok := obj["properties"].(map[string]any)
	if !ok {
		return nil
	}
	field, _ := props["field"].(string)
	if field != "text" {
		return nil
	}
	delta, ok := props["delta"].(string)
	if !ok || delta == "" {
		return nil
	}

	p.sessionErr = nil
	partID, _ := props["partID"].(string)
	p.markStreamed(partID)
	if p.partTypes[partID] == "reasoning" {
		return []harness.Event{{Type: harness.EventReasoning, Reasoning: delta}}
	}

	p.lastText += delta
	return []harness.Event{{Type: harness.EventText, Text: delta}}
}

// parseToolPart emits a tool call and its result when the tool reaches a
// terminal state (completed or error). The argument is pulled from state.input
// using the opencode tool-name allowlist.
func parseToolPart(part map[string]any) []harness.Event {
	name, _ := part["tool"].(string)
	if name == "" {
		name, _ = part["name"].(string)
	}
	if name == "" {
		return nil
	}
	state, ok := part["state"].(map[string]any)
	if !ok {
		return nil
	}
	status, _ := state["status"].(string)
	if status != "completed" && status != "error" {
		return nil
	}

	input, _ := state["input"].(map[string]any)
	id, _ := part["id"].(string)
	return []harness.Event{
		{
			Type:     harness.EventToolCall,
			ToolID:   id,
			ToolName: name,
			ToolArgs: jsonObjectString(input),
		},
		{
			Type:       harness.EventToolResult,
			ToolID:     id,
			ToolName:   name,
			ToolOutput: opencodeToolOutput(state),
			ToolError:  status == "error",
		},
	}
}

func jsonObjectString(input map[string]any) string {
	if input == nil {
		return ""
	}
	b, err := json.Marshal(input)
	if err != nil {
		return ""
	}
	return string(b)
}

func opencodeToolOutput(state map[string]any) string {
	if output, ok := firstStringField(state, "output", "stdout", "stderr", "error"); ok {
		return output
	}
	if metadata, ok := state["metadata"].(map[string]any); ok {
		if output, ok := firstStringField(metadata, "output", "stdout", "stderr", "error"); ok {
			return output
		}
	}
	return ""
}

func firstStringField(m map[string]any, keys ...string) (string, bool) {
	for _, key := range keys {
		value, ok := m[key]
		if !ok {
			continue
		}
		if s, ok := value.(string); ok {
			return s, true
		}
	}
	return "", false
}

func (p *parser) parseStepStart(obj map[string]any) []harness.Event {
	return p.startStep(eventTimestamp(obj))
}

func (p *parser) startStep(startedAt int) []harness.Event {
	// A new assistant step starts a new visible text block. Keep usage until
	// the final step so multi-step runs (tool call + answer) get aggregated.
	p.lastText = ""
	p.partTypes = nil
	p.streamedParts = nil
	p.sessionErr = nil
	if p.startedAt == 0 {
		p.startedAt = startedAt
	}
	return nil
}

func (p *parser) parseStepFinish(obj map[string]any) []harness.Event {
	part, ok := eventPart(obj)
	if !ok {
		return nil
	}
	return p.finishStep(part, eventTimestamp(obj))
}

func (p *parser) finishStep(part map[string]any, endedAt int) []harness.Event {
	if usage := extractOpencodeUsage(part); usage != nil {
		p.addUsage(usage)
	}

	reason, _ := part["reason"].(string)
	if !isFinalStepReason(reason) {
		// This step ended because the model requested tools. The final answer
		// should come in a later step, so do not use any pre-tool text as the
		// result.
		p.lastText = ""
		p.partTypes = nil
		p.streamedParts = nil
		return nil
	}

	return p.emitResult(endedAt)
}

// parseUsageEvent records a standalone usage event if opencode emits one.
// Current opencode places tokens/cost on step_finish, but accepting this shape
// keeps the parser tolerant of versions that split usage into its own event.
func (p *parser) parseUsageEvent(obj map[string]any) []harness.Event {
	if usage := extractOpencodeUsage(obj); usage != nil {
		p.addUsage(usage)
	}
	if p.lastText == "" {
		return nil
	}
	endedAt := intFieldOr(obj, "timestamp", 0)
	return p.emitResult(endedAt)
}

// parseSessionStatus handles both legacy string ("idle") and current object
// ({"type":"idle"}) status payloads. If the turn recorded a session.error that
// was not cleared by subsequent recovery progress, going idle fails the turn.
func (p *parser) parseSessionStatus(obj map[string]any) lineResult {
	props, ok := obj["properties"].(map[string]any)
	if !ok {
		return lineResult{}
	}
	if !isIdleStatus(props["status"]) {
		return lineResult{}
	}
	if p.sessionErr != nil {
		err := p.sessionErr
		p.reset()
		return lineResult{idle: true, err: err}
	}
	return lineResult{events: p.emitResult(0), idle: true}
}

func isIdleStatus(v any) bool {
	switch status := v.(type) {
	case string:
		return status == "idle"
	case map[string]any:
		typ, _ := status["type"].(string)
		return typ == "idle"
	default:
		return false
	}
}

func (p *parser) recordSessionError(obj map[string]any) {
	var raw any
	if props, ok := obj["properties"].(map[string]any); ok {
		raw = props["error"]
	}
	if raw == nil {
		raw = obj["error"]
	}
	p.sessionErr = errorFromPayload(raw)
}

func errorFromPayload(raw any) error {
	if m, ok := raw.(map[string]any); ok {
		if name, ok := m["name"].(string); ok {
			name = strings.TrimSpace(name)
			if name != "" && !strings.ContainsAny(name, "\r\n") {
				return fmt.Errorf("opencode turn failed: %s", name)
			}
		}
	}
	return errors.New("opencode turn failed")
}

func errorFromRawJSON(raw json.RawMessage) error {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return errors.New("opencode turn failed")
	}
	return errorFromPayload(v)
}

func (p *parser) addUsage(u *harness.Usage) {
	if u == nil {
		return
	}
	p.haveUsage = true
	p.usage.InputTokens += u.InputTokens
	p.usage.OutputTokens += u.OutputTokens
	p.usage.CacheReadInputTokens += u.CacheReadInputTokens
	p.usage.CacheCreationInputTokens += u.CacheCreationInputTokens
	p.usage.TotalCostUSD += u.TotalCostUSD
	p.usage.DurationMS += u.DurationMS
	if u.NumTurns != 0 {
		p.usage.NumTurns += u.NumTurns
	} else {
		p.usage.NumTurns++
	}
}

func (p *parser) emitResult(endedAt int) []harness.Event {
	if p.lastText == "" && !p.haveUsage {
		return nil
	}

	var usage *harness.Usage
	if p.haveUsage {
		u := p.usage
		if p.startedAt != 0 && endedAt > p.startedAt {
			u.DurationMS = endedAt - p.startedAt
		}
		usage = &u
	}

	result := p.lastText
	p.reset()

	return []harness.Event{{
		Type:   harness.EventResult,
		Result: result,
		Usage:  usage,
	}}
}

func (p *parser) reset() {
	p.lastText = ""
	p.usage = harness.Usage{}
	p.haveUsage = false
	p.startedAt = 0
	p.partTypes = nil
	p.streamedParts = nil
	p.sessionErr = nil
}

func (p *parser) rememberPart(part map[string]any) {
	id, _ := part["id"].(string)
	partType, _ := part["type"].(string)
	if id == "" || partType == "" {
		return
	}
	p.ensurePartState()
	p.partTypes[id] = partType
}

func (p *parser) markStreamed(partID string) {
	if partID == "" {
		return
	}
	p.ensurePartState()
	p.streamedParts[partID] = true
}

func (p *parser) wasStreamed(part map[string]any) bool {
	id, _ := part["id"].(string)
	if id == "" || p.streamedParts == nil {
		return false
	}
	return p.streamedParts[id]
}

func (p *parser) ensurePartState() {
	if p.partTypes == nil {
		p.partTypes = make(map[string]string)
	}
	if p.streamedParts == nil {
		p.streamedParts = make(map[string]bool)
	}
}

func eventPart(obj map[string]any) (map[string]any, bool) {
	if part, ok := obj["part"].(map[string]any); ok {
		return part, true
	}
	props, ok := obj["properties"].(map[string]any)
	if !ok {
		return nil, false
	}
	part, ok := props["part"].(map[string]any)
	return part, ok
}

func eventTimestamp(obj map[string]any) int {
	if timestamp := intFieldOr(obj, "timestamp", 0); timestamp != 0 {
		return timestamp
	}
	props, ok := obj["properties"].(map[string]any)
	if !ok {
		return 0
	}
	return intFieldOr(props, "time", 0)
}

func isFinalStepReason(reason string) bool {
	switch reason {
	case "", "tool-calls", "tool_calls":
		return false
	default:
		return true
	}
}

func extractOpencodeUsage(obj map[string]any) *harness.Usage {
	if part, ok := obj["part"].(map[string]any); ok {
		if usage := extractOpencodeUsageFromMap(part); usage != nil {
			return usage
		}
	}
	return extractOpencodeUsageFromMap(obj)
}

func extractOpencodeUsageFromMap(obj map[string]any) *harness.Usage {
	// Claude Code-compatible usage shape, useful for standalone usage events.
	if usage := harness.ExtractUsage(obj); usage != nil {
		return usage
	}

	if raw, ok := obj["usage"].(map[string]any); ok {
		if usage := extractOpencodeTokenUsage(raw, obj); usage != nil {
			return usage
		}
	}
	if raw, ok := obj["tokens"].(map[string]any); ok {
		return extractOpencodeTokenUsage(raw, obj)
	}
	return nil
}

func extractOpencodeTokenUsage(tokens, container map[string]any) *harness.Usage {
	inputTokens, ok := intAnyField(tokens, "input", "input_tokens")
	if !ok {
		return nil
	}
	outputTokens, ok := intAnyField(tokens, "output", "output_tokens")
	if !ok {
		return nil
	}

	u := &harness.Usage{
		InputTokens:  inputTokens,
		OutputTokens: outputTokens,
	}

	if cache, ok := tokens["cache"].(map[string]any); ok {
		u.CacheReadInputTokens = intFieldOr(cache, "read", 0)
		u.CacheCreationInputTokens = intFieldOr(cache, "write", 0)
	}
	if v, ok := intAnyField(tokens, "cache_read_input_tokens", "cached_input_tokens", "cacheRead"); ok {
		u.CacheReadInputTokens = v
	}
	if v, ok := intAnyField(tokens, "cache_creation_input_tokens", "cacheWrite"); ok {
		u.CacheCreationInputTokens = v
	}

	if v, ok := floatAnyField(container, "cost", "total_cost_usd"); ok {
		u.TotalCostUSD = v
	} else if v, ok := floatAnyField(tokens, "cost", "total_cost_usd"); ok {
		u.TotalCostUSD = v
	}

	u.NumTurns = intFieldOr(container, "num_turns", intFieldOr(tokens, "num_turns", 0))
	u.DurationMS = intFieldOr(container, "duration_ms", intFieldOr(tokens, "duration_ms", 0))

	return u
}

// hasTimeEnd reports whether part.time.end is present and non-zero.
func hasTimeEnd(part map[string]any) bool {
	t, ok := part["time"].(map[string]any)
	if !ok {
		return false
	}
	end, ok := t["end"]
	if !ok || end == nil {
		return false
	}
	switch v := end.(type) {
	case float64:
		return v != 0
	case int:
		return v != 0
	case json.Number:
		i, err := v.Int64()
		return err == nil && i != 0
	case bool:
		return v
	case string:
		return v != ""
	}
	return true
}

func intFieldOr(m map[string]any, key string, fallback int) int {
	v, ok := intAnyField(m, key)
	if !ok {
		return fallback
	}
	return v
}

func intAnyField(m map[string]any, keys ...string) (int, bool) {
	for _, key := range keys {
		v, ok := m[key]
		if !ok {
			continue
		}
		if n, ok := intValue(v); ok {
			return n, true
		}
	}
	return 0, false
}

func intValue(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			return 0, false
		}
		return int(i), true
	}
	return 0, false
}

func floatAnyField(m map[string]any, keys ...string) (float64, bool) {
	for _, key := range keys {
		v, ok := m[key]
		if !ok {
			continue
		}
		if f, ok := floatValue(v); ok {
			return f, true
		}
	}
	return 0, false
}

func floatValue(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		if err != nil {
			return 0, false
		}
		return f, true
	}
	return 0, false
}
