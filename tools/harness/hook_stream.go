package main

import (
	"encoding/json"
	"errors"
	"io"
)

// streamHookInput extracts what the guard needs from a hook input too large to
// buffer: the tool name, the agent, the cwd and the tool's file_path /
// notebook_path / command. Everything else (a huge "content") is skipped token
// by token, never kept. On a JSON error it returns what it has found so far
// together with the error, so that the caller can still refuse an edit tool.
func streamHookInput(r io.Reader) (*hookInput, error) {
	in := &hookInput{ToolInput: map[string]any{}}
	dec := json.NewDecoder(r)
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		if err == nil {
			err = errors.New("hook input is not a JSON object")
		}
		return in, err
	}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return in, err
		}
		key, _ := kt.(string)
		var dst *string
		switch key {
		case "hook_event_name":
			dst = &in.Event
		case "session_id":
			dst = &in.SessionID
		case "cwd":
			dst = &in.Cwd
		case "tool_name":
			dst = &in.ToolName
		case "agent_id":
			dst = &in.AgentID
		case "agent_type":
			dst = &in.AgentType
		case "tool_input":
			if err := streamToolInput(dec, in); err != nil {
				return in, err
			}
			continue
		}
		if dst != nil {
			var s string
			if err := dec.Decode(&s); err != nil {
				var ute *json.UnmarshalTypeError
				if !errors.As(err, &ute) {
					return in, err
				}
			}
			*dst = s
			continue
		}
		if err := skipJSONValue(dec); err != nil {
			return in, err
		}
	}
	if _, err := dec.Token(); err != nil { // the closing brace
		return in, err
	}
	return in, nil
}

func streamToolInput(dec *json.Decoder, in *hookInput) error {
	t, err := dec.Token()
	if err != nil {
		return err
	}
	if t != json.Delim('{') {
		return skipRest(dec, t)
	}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return err
		}
		switch key, _ := kt.(string); key {
		case "file_path", "notebook_path", "command":
			var s string
			if err := dec.Decode(&s); err != nil {
				var ute *json.UnmarshalTypeError
				if !errors.As(err, &ute) {
					return err
				}
			}
			in.ToolInput[key] = s
		default:
			if err := skipJSONValue(dec); err != nil {
				return err
			}
		}
	}
	_, err = dec.Token() // the closing brace
	return err
}

// skipJSONValue consumes one value.
func skipJSONValue(dec *json.Decoder) error {
	t, err := dec.Token()
	if err != nil {
		return err
	}
	return skipRest(dec, t)
}

// skipRest consumes the rest of the value whose first token is t.
func skipRest(dec *json.Decoder, t json.Token) error {
	d, ok := t.(json.Delim)
	if !ok || (d != '{' && d != '[') {
		return nil
	}
	depth := 1
	for depth > 0 {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		if d, ok := t.(json.Delim); ok {
			if d == '{' || d == '[' {
				depth++
			} else {
				depth--
			}
		}
	}
	return nil
}
