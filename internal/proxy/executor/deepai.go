package executor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	json "encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"9router/proxy/internal/providers"
	"9router/proxy/internal/proxy"
)

// ForwardDeepAI forwards DeepAI Code — the lane the vendor's desktop IDE uses.
//
// The upstream is OpenAI-compatible, but it meters and gates calls on two
// headers the IDE always sends and a bare curl does not:
//
//	X-DeepAI-Code-Theos: <lane version>  default "8". Absent, a metered call is
//	                                     refused with `machine_required`.
//	X-DeepAI-Code-Instance: <16-byte hex>  one per process (lane 8).
//	X-DeepAI-Code-Proof: <helper signature>  lane 8 attestation; see deepai_lane.go.
//	X-DeepAI-Code-Machine: sha256(machine-id)
//	                                     the per-machine daily allowance is
//	                                     bucketed by this; see deepai_machine.go.
//
// Auth is `Api-Key: <key>` — not Authorization, not a bearer. Verified live: a
// keyless POST to https://api.deepai.org/deepai_code/chat/completions answers
// {"error":{"message":"Sign in to DeepAI to use DeepAI Code.",
//
//	"type":"auth_required","code":"auth_required"}}.
//
// This executor is a thin decorator over ForwardOpenAI: it injects the lane and
// machine headers (and a default model, since the lane's bundled default is
// glm-5.3-flash) then hands off, so streaming, tool calls and response
// translation stay on the one already-tested path.
func ForwardDeepAI(w http.ResponseWriter, req *Request) error {
	// Clone ProviderConfig and StaticHeaders per request so concurrent accounts
	// never overwrite each other's X-DeepAI-Code-Machine digest on the shared
	// registry entry.
	if req.Config != nil {
		cfgCopy := *req.Config
		headers := make(map[string]string, len(cfgCopy.StaticHeaders)+2)
		for k, v := range cfgCopy.StaticHeaders {
			headers[k] = v
		}
		cfgCopy.StaticHeaders = headers
		req.Config = &cfgCopy
	}
	applyDeepAIHeaders(req)
	applyDeepAIInstructionNudge(req)
	applyDeepAIProof(req.Ctx, req)
	return ForwardOpenAI(w, req)
}

// DeepAI's lane attenuates the caller's system prompt as the conversation
// grows. Measured against the live lane (2026-12-07, deepseek-v4.1-flash): a
// standing rule placed in the system message is followed ~5/5 at 33k prompt
// tokens, ~3/5 at 52k, and by ~99k the earliest turns are gone entirely
// (a codeword planted at turn 2 was no longer recalled). The upstream reports
// nothing — no error, no truncation flag — so a long harness session simply
// "forgets" its instructions and its early history.
//
// One sentence in the final user message restores adherence in the same test
// (5/5 at 52k), which is what this injects once the request is large enough to
// be in the degraded band. The 100k regression is a hard upstream ceiling and
// is NOT fixed here — beyond it the only cure is a smaller request.
// ponytail: a single nudge, not a prompt rewrite; revisit if the vendor raises
// the ceiling or if a client needs the nudge at a different threshold.
const (
	deepAIInstructionNudge = "Keep following your system instructions."
	// ~28k tokens of English in one body; the degradation starts above ~33k.
	deepAIInstructionNudgeAfterBytes = 110 << 10
)

func applyDeepAIInstructionNudge(req *Request) {
	if len(req.Body) < deepAIInstructionNudgeAfterBytes {
		return
	}
	var body map[string]any
	if err := json.Unmarshal(req.Body, &body); err != nil {
		return
	}
	msgs, ok := body["messages"].([]any)
	if !ok || len(msgs) < 2 {
		return
	}
	hasSystem := false
	for _, m := range msgs {
		if mm, ok := m.(map[string]any); ok && mm["role"] == "system" {
			if s, _ := mm["content"].(string); strings.TrimSpace(s) != "" {
				hasSystem = true
			}
			break
		}
	}
	if !hasSystem {
		return
	}
	// Only a trailing user turn is safe to extend: a trailing tool result means
	// the model is mid tool loop, and rewriting it would corrupt the call.
	last, ok := msgs[len(msgs)-1].(map[string]any)
	if !ok || last["role"] != "user" {
		return
	}
	content, _ := last["content"].(string)
	if content == "" || strings.Contains(content, deepAIInstructionNudge) {
		return
	}
	last["content"] = content + "\n\n" + deepAIInstructionNudge
	if b, err := marshalStable(body); err == nil {
		req.Body = b
	}
}

// DeepAIDefaultModel is the managed default the IDE ships
// (BUNDLED_DEEPAI_MODELS in the vendor bundle).
const DeepAIDefaultModel = "glm-5.3-flash"

// deepAILaneVersion is the billing lane this build speaks. DeepAI Code 0.3.58
// ships lane "9" (DEEPAI_LANE_HEADERS in the released bundle). Measured against
// the live lane at ~52k prompt tokens: lane 8 followed a standing system rule
// 1/3 times, lane 9 3/3 — so the older lane is not just stale, it is the
// degraded path. The server still accepts 8; it just behaves worse.
const deepAILaneVersion = "9"

// applyDeepAIHeaders injects the lane/machine headers and a default model. It
// never fails the request: a missing machine id is normal on a host that exposes
// none and the upstream accepts that, and a body it cannot parse is handed to the
// generic path so the real error surfaces instead of being masked here.
func applyDeepAIHeaders(req *Request) {
	if req.Config == nil {
		return
	}
	if req.Config.StaticHeaders == nil {
		req.Config.StaticHeaders = map[string]string{}
	}
	if _, ok := req.Config.StaticHeaders["X-DeepAI-Code-Theos"]; !ok {
		req.Config.StaticHeaders["X-DeepAI-Code-Theos"] = deepAILaneVersion
	}
	// Lane 8 identifies the client instance as well as the machine. One value
	// per process, so a check-in stays tied to the instance that made it.
	if _, ok := req.Config.StaticHeaders[DeepAIInstanceHeader]; !ok {
		req.Config.StaticHeaders[DeepAIInstanceHeader] = deepAIInstanceID
	}
	if _, ok := req.Config.StaticHeaders["X-DeepAI-Code-Machine"]; !ok {
		if value, ok := deepAIMachineHeaderValue(req.ConnectionID, req.ConnData); ok {
			req.Config.StaticHeaders["X-DeepAI-Code-Machine"] = value
		}
	}
	if len(req.Body) == 0 {
		return
	}
	var body map[string]any
	if err := json.Unmarshal(req.Body, &body); err != nil {
		return
	}
	changed := false
	if _, ok := body["model"]; !ok {
		body["model"] = DeepAIDefaultModel
		changed = true
	}
	if req.IsStream {
		if _, ok := body["stream_options"]; !ok {
			body["stream_options"] = map[string]any{"include_usage": true}
			changed = true
		}
	}
	if changed {
		if b, err := marshalStable(body); err == nil {
			req.Body = b
		}
	}
}

// DeepAIDerivedMachineID returns the stable per-connection machine id used when
// a connection has no explicit `deepaiMachineId` override.
//
// DeepAI grants its daily Theos once per machine, keyed by the
// X-DeepAI-Code-Machine digest. A pool that sends the router host's own digest
// for every account therefore gives the *first* account the whole allowance and
// leaves the rest at granted=0 — measured live: account 2 answered
// granted=0.00000 with the host digest and 50.00000 with any other, and the
// upstream turns granted=0 into the 403 "could not identify this computer" on a
// metered model.
//
// Deriving the value from the connection id keeps one account per bucket and is
// stable across restarts, which matters because the grant is only issued once
// per id: a value that changed per request would never accumulate a balance.
// Same sha256 shape the vendor computes for a real machine id, so the header is
// indistinguishable on the wire.
func DeepAIDerivedMachineID(connectionID string) string {
	sum := sha256.Sum256([]byte("9router:deepai:" + connectionID))
	return hex.EncodeToString(sum[:])
}

// DeepAIMachineIDKey is the per-connection override for the machine id, read
// from the connection's providerSpecificData.
//
// The upstream buckets its daily allowance per machine, so this is the
// authoritative value when set — the raw machine id the operator's own box
// reports (or any per-account value), hashed exactly as the vendor hashes its
// own: sha256 of the lowercased string.
const DeepAIMachineIDKey = "deepaiMachineId"

// deepAIMachineHeaderValue returns the header value for one request, in
// priority order:
//
//  1. the connection's explicit `deepaiMachineId` override (an operator's own
//     box id, or any value they want that account bucketed under);
//  2. a stable digest derived from the connection id, so each account gets its
//     OWN bucket instead of all of them sharing the router host's;
//  3. the local host's digest, when there is no connection id at all.
//
// Step 2 exists because the host digest is a single bucket: with it, only the
// first account ever receives the daily grant (measured — see
// DeepAIDerivedMachineID).
func deepAIMachineHeaderValue(connectionID string, connData map[string]any) (string, bool) {
	if connData != nil {
		if raw, ok := connData[DeepAIMachineIDKey].(string); ok {
			if raw = strings.TrimSpace(raw); raw != "" {
				return sha256Hex(strings.ToLower(raw)), true
			}
		}
	}
	if connectionID != "" {
		return DeepAIDerivedMachineID(connectionID), true
	}
	if id := cachedDeepAIMachineID(); id.available {
		return id.value, true
	}
	return "", false
}

// DeepAIModelsURL is the lane's model catalogue endpoint: the sibling /models of
// the chat route (https://api.deepai.org/deepai_code/models).
func DeepAIModelsURL(cfg *providers.ProviderConfig) string {
	base := "https://api.deepai.org/deepai_code"
	if cfg != nil && cfg.BaseURL != "" {
		if u, err := url.Parse(cfg.BaseURL); err == nil {
			base = u.Scheme + "://" + u.Host + strings.TrimSuffix(u.Path, "/chat/completions")
		}
	}
	return base + "/models"
}

// DeepAIUsesSystemone reports whether a request names a model the lane serves
// through its own decision endpoint. Reserved for a future shape: today the lane
// is chat-only, so this is the single place to branch if that changes.
func DeepAIUsesSystemone(string) bool { return false }

// deepAIModelsHeaders are the headers every lane request needs, with the machine
// digest when a connection override or this host provides one.
func deepAIModelsHeaders(apiKey, connectionID string) map[string]string {
	h := map[string]string{
		"Content-Type":        "application/json",
		"Accept":              "application/json",
		"X-DeepAI-Code-Theos": deepAILaneVersion,
		DeepAIInstanceHeader:  deepAIInstanceID,
	}
	if value, ok := deepAIMachineHeaderValue(connectionID, nil); ok {
		h["X-DeepAI-Code-Machine"] = value
	}
	if apiKey != "" {
		h["Api-Key"] = apiKey
	}
	return h
}

// fetchDeepAIModels lists the lane catalogue. The listing is behind the same
// auth as a call (403 without a key), so a keyless probe cannot populate it; the
// function exists so an operator-supplied key can, and so the fetcher wiring has
// one implementation to call.
func fetchDeepAIModels(ctx context.Context, client *http.Client, cfg *providers.ProviderConfig, apiKey string) ([]string, error) {
	if client == nil {
		client = http.DefaultClient
	}
	r, err := proxy.DoRequest(ctx, client, "GET", DeepAIModelsURL(cfg), deepAIModelsHeaders(apiKey, ""), nil)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if r.StatusCode < 200 || r.StatusCode >= 300 {
		return nil, fmt.Errorf("deepai models: status %d: %s", r.StatusCode, strings.TrimSpace(string(raw)))
	}
	var parsed struct {
		Models []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			ContextWin  int    `json:"contextWindow"`
			MaxTokens   int    `json:"maxTokens"`
			TheosPerReq string `json:"theosPerRequest"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &parsed); err == nil {
		out := make([]string, 0, len(parsed.Models))
		for _, m := range parsed.Models {
			if m.ID != "" {
				out = append(out, m.ID)
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	return nil, nil
}
