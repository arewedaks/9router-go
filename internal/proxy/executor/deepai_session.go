package executor

import (
	json "encoding/json/v2"
	"regexp"
	"strings"
)

// DeepAI Code 0.3.60's harness (src/deepai/modelTransport.ts) does two things
// to every model call before forwarding it:
//
//   - It forwards the client's session affinity as X-Session-Affinity and, when
//     the body has no prompt_cache_key, copies the affinity into it.
//   - For the reasoning models it replays reasoning_content on assistant
//     messages from the client's reasoning/reasoning_details fields, because
//     those models require it on assistant history.
//
// Both are session-memory signals: without the affinity the server cannot pin
// the conversation, and without the replayed reasoning a reasoning model sees
// its own earlier turns as content-only and behaves as if it forgot them.
var deepAISessionKeyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)

// deepAIReasoningReplayModels mirrors REASONING_REPLAY_MODELS in the vendor
// bundle.
var deepAIReasoningReplayModels = map[string]bool{
	"deepseek-v4.1-flash":      true,
	"deepseek-v4.1-flash-fast": true,
	"deepai-cyber":             true,
	"mimo-2.6-flash":           true,
	"mimo-2.6-pro":             true,
	"glm-5.3":                  true,
	"glm-5.3-flash":            true,
	"kimi-k3":                  true,
	"kimi-k3.1-pro":            true,
	"minimax-m3":               true,
	"minimax-m3.1-flash":       true,
}

// applyDeepAISession forwards the session affinity and seeds prompt_cache_key.
func applyDeepAISession(req *Request) {
	if req == nil || req.Config == nil {
		return
	}
	sid := strings.TrimSpace(req.SessionID)
	if sid == "" {
		return
	}
	if req.Config.StaticHeaders == nil {
		req.Config.StaticHeaders = map[string]string{}
	}
	if _, ok := req.Config.StaticHeaders["X-Session-Affinity"]; !ok {
		req.Config.StaticHeaders["X-Session-Affinity"] = sid
	}
	if len(req.Body) == 0 {
		return
	}
	var body map[string]any
	if err := json.Unmarshal(req.Body, &body); err != nil {
		return
	}
	if _, ok := body["prompt_cache_key"]; ok || !deepAISessionKeyPattern.MatchString(sid) {
		return
	}
	body["prompt_cache_key"] = sid
	if b, err := marshalStable(body); err == nil {
		req.Body = b
	}
}

// applyDeepAIReasoningReplay fills reasoning_content on assistant messages and
// folds the developer role into system (DeepAI does not accept developer).
func applyDeepAIReasoningReplay(req *Request) {
	if req == nil || len(req.Body) == 0 {
		return
	}
	var body map[string]any
	if err := json.Unmarshal(req.Body, &body); err != nil {
		return
	}
	msgs, ok := body["messages"].([]any)
	if !ok {
		return
	}
	model, _ := body["model"].(string)
	replay := deepAIReasoningReplayModels[strings.TrimPrefix(model, "deepai/")]
	changed := false
	for _, raw := range msgs {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		role, _ := m["role"].(string)
		if role == "developer" {
			m["role"] = "system"
			role = "system"
			changed = true
		}
		if role != "assistant" || !replay {
			continue
		}
		if rc, _ := m["reasoning_content"].(string); strings.TrimSpace(rc) != "" {
			continue
		}
		text := ""
		if r, ok := m["reasoning"].(string); ok && r != "" {
			text = r
		}
		if text == "" {
			if details, ok := m["reasoning_details"].([]any); ok {
				var sb strings.Builder
				for _, d := range details {
					dm, ok := d.(map[string]any)
					if !ok {
						continue
					}
					if t, ok := dm["text"].(string); ok && t != "" {
						sb.WriteString(t)
					} else if s, ok := dm["summary"].(string); ok && s != "" {
						sb.WriteString(s)
					}
				}
				text = sb.String()
			}
		}
		if text != "" {
			m["reasoning_content"] = text
			changed = true
		}
	}
	if changed {
		if b, err := marshalStable(body); err == nil {
			req.Body = b
		}
	}
}
