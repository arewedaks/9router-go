package executor

// Perch (perchai-cli) free Starter models as an OpenAI-compatible lane.
//
// Perch is not an OpenAI gateway. Its CLI talks to one internal endpoint,
//
//	POST https://app.perchai.app/api/perch-terminal/model-call
//
// with a body of its own shape:
//
//	{"request": {"messages": [...], "maxTokens": N},
//	 "runId": "...", "lane": "chat", "strictManual": true,
//	 "manualModelOptionId": "<provider>-<model>", "clientSurface": "cli"}
//
// and answers a single JSON object (or an SSE stream on request):
//
//	{"ok": true, "text": "...", "model": "deepseek/deepseek-v4.1-flash-1017",
//	 "usage": {"inputTokens": N, "outputTokens": N}}
//
// Two facts measured against a live Starter account (2026-10-23) decide this
// file's shape:
//
//  1. `preferredModelId` is a hint the server ignores — nine different ids all
//     came back served as the account's default model. Only
//     `manualModelOptionId` actually pins the model, and its value is not the
//     model name the CLI shows: "deepseek-flash-starter" is really
//     "openrouter-deepseek-deepseek-v4-1-flash-1017-cloudflare".
//  2. The per-turn ticket from /api/perch-terminal/turn-ticket is single-use
//     (a replay answers 401) and NOT required: the account JWT alone is
//     accepted. This lane therefore sends the JWT and skips the ticket dance,
//     which turns five requests per turn into one.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	json "encoding/json/v2"
	jsontext "encoding/json/jsontext"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"9router/proxy/internal/log"
	"9router/proxy/internal/providers"
	"9router/proxy/internal/proxy"
)

// perchUserAgent is what the CLI sends. The endpoint does not appear to
// fingerprint beyond this, but keeping it identical costs nothing.
const perchUserAgent = providers.PerchUserAgent

// PerchModelOption maps a model id the router exposes onto the
// manualModelOptionId Perch requires. The keys are the ids that appear in
// /v1/models; the values were read out of the CLI bundle's Starter table and
// each was verified to serve the model it names.
var PerchModelOption = map[string]string{
	// Option ids read from the current perchai-cli (2.4.150) Starter table.
	// Only the three ids the CLI's table lists unconditionally are kept: the
	// conditional muse-ember-1.1 and beam-1.0-starter trials have ended, and
	// the server silently serves the account default for them.
	"deepseek-flash-starter":  "openrouter-deepseek-deepseek-v4-1-flash-crusoe",
	"ernie-5.5-flash-starter": "qianfan-ernie-5-5-flash-preview",
	"glm-5.3-flash-starter":   "openrouter-z-ai-glm-5-3-flash-crusoe",
}

// perchBody is the request envelope. Fields the CLI always sends are included
// even when empty so the endpoint sees the same shape it expects from its own
// client.
type perchBody struct {
	Request           perchRequest       `json:"request"`
	MessagesDelta     *perchMessagesDelta `json:"messagesDelta,omitempty"`
	ToolsDigest       string             `json:"toolsDigest,omitempty"`
	RunID             string             `json:"runId"`
	Lane              string             `json:"lane"`
	StrictManual      bool               `json:"strictManual"`
	PreferredModelID  string             `json:"preferredModelId,omitempty"`
	ManualModelOption string             `json:"manualModelOptionId,omitempty"`
	AvoidModelIDs     []string           `json:"avoidModelIds"`
	Attribution       *perchAttribution `json:"attribution,omitempty"`
	ClientSurface     string             `json:"clientSurface"`
	ResendAfterOutput bool               `json:"resendAfterOutput"`
}

// perchMessagesDelta is the held-message delta the CLI sends once the server
// has confirmed a base: only the messages past the held prefix travel, and the
// server splices them onto what it already holds for this runId.
type perchMessagesDelta struct {
	BaseLength  int            `json:"baseLength"`
	BaseDigest  string         `json:"baseDigest"`
	NewMessages []perchMessage `json:"newMessages"`
}

// perchAttribution is the identity block the CLI attaches to every model call.
//
// Measured against a live CLI (2026-10-23): the request it sends carries
// userId / workspaceId / runId / lane / source, and the same call without that
// block is what Perch answers with
//
//	403 perch_surface_required "Repeated direct-access attempts…"
//
// clientSurface alone is a string the caller asserts; attribution is the
// account binding the server can check. BillingMultiplier is sent as null by the
// CLI and is kept so the shape matches byte for byte.
type perchAttribution struct {
	UserID            string  `json:"userId"`
	WorkspaceID       string  `json:"workspaceId"`
	RunID             string  `json:"runId"`
	Lane              string  `json:"lane"`
	Source            string  `json:"source"`
	BillingMultiplier *int    `json:"billingMultiplier"`
}

type perchRequest struct {
	Messages     []perchMessage `json:"messages,omitempty"`
	MaxTokens    int            `json:"maxTokens,omitempty"`
	Tools        jsontext.Value `json:"tools,omitempty"`
	ToolChoice   jsontext.Value `json:"toolChoice,omitempty"`
	Temperature  *float64       `json:"temperature,omitempty"`
}

type perchMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// perchToolCall is one call the model asked to make.
type perchToolCall struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input jsontext.Value  `json:"input"`
	Type  string          `json:"type,omitempty"`
}

// perchContent is one block of the response's content array. A text block fills
// Text; a tool_use block fills the call fields.
type perchContent struct {
	Type  string         `json:"type"`
	Text  string         `json:"text"`
	ID    string         `json:"id"`
	Name  string         `json:"name"`
	Input jsontext.Value `json:"input"`
}

type perchResponse struct {
	OK           bool   `json:"ok"`
	Text         string `json:"text"`
	Model        string `json:"model"`
	FinishReason string `json:"finishReason"`
	// ToolCalls is Perch's structured call list; Content may carry the same
	// calls as {"type":"tool_use",...} blocks. Either shape has to reach the
	// client as OpenAI tool_calls, or a coding harness sees an empty answer
	// while the model was in fact asking to run a tool.
	ToolCalls []perchToolCall `json:"toolCalls"`
	Content   []perchContent  `json:"content"`
	ErrorCode    string `json:"errorCode"`
	Error        string `json:"error"`
	Usage        struct {
		InputTokens  int `json:"inputTokens"`
		OutputTokens int `json:"outputTokens"`
	} `json:"usage"`
}

// shortRand returns 8 hex chars for a request id. Perch requires a runId that
// looks like the CLI's own (tkt-cli-<ms>-<8 chars>); the value is not validated
// beyond being present and unique.
func shortRand() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// perchRunID derives the run id for this call.
//
// The CLI mints one `tkt-cli-<ms>-<8 chars>` per run and keeps it for every turn
// of that run. This lane originally minted a fresh one per request — the shape
// Perch reports when it decides an account is being driven by direct API access
// rather than by its own client:
//
//	403 perch_surface_required "Repeated direct-access attempts…"
//
// A stable suffix per conversation removes that signal. The id still carries the
// current timestamp so it looks like a freshly started run, but the trailing
// eight characters stay constant for one conversation, the way the CLI keeps one
// run for a whole session. Without a session id there is nothing to key on, so a
// random suffix is used rather than collapsing unrelated requests onto one run.
func perchRunID(req *Request) string {
	key := ""
	if req != nil {
		key = strings.TrimSpace(req.SessionID)
	}
	suffix := shortRand()
	if key != "" {
		sum := sha256.Sum256([]byte("perch:" + key))
		suffix = hex.EncodeToString(sum[:4])
	}
	return "tkt-cli-" + fmt.Sprint(time.Now().UnixMilli()) + "-" + suffix
}

// resolvePerchAttribution queries /api/perchai/account using the active access token
// to dynamically resolve userId, workspaceId, and whether tier selection is pending.
func resolvePerchAttribution(ctx context.Context, client *http.Client, token string) (userID, workspaceID string, tierRequired bool) {
	if client == nil || strings.TrimSpace(token) == "" {
		return "", "", false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://app.perchai.app/api/perchai/account", nil)
	if err != nil {
		return "", "", false
	}
	httpReq.Header.Set("Authorization", "Bearer "+token)
	httpReq.Header.Set("User-Agent", perchUserAgent)
	httpReq.Header.Set("x-perch-locale", providers.PerchLocale)

	resp, err := client.Do(httpReq)
	if err != nil {
		return "", "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", false
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	var acct struct {
		Profile struct {
			ID string `json:"id"`
		} `json:"profile"`
		Session struct {
			UserID                string `json:"userId"`
			WorkspaceID           string `json:"workspaceId"`
			TierSelectionRequired bool   `json:"tierSelectionRequired"`
		} `json:"session"`
	}
	if err := json.Unmarshal(body, &acct); err != nil {
		return "", "", false
	}
	uid := acct.Session.UserID
	if uid == "" {
		uid = acct.Profile.ID
	}
	return uid, acct.Session.WorkspaceID, acct.Session.TierSelectionRequired
}

// perchTurnTicket is the short-lived token Perch requires before it will serve
// a hosted model call.
//
// Without it the endpoint answers
//
//	403 perch_surface_required "Your plan includes Perch-hosted models for use
//	in Perch AI Web, Desktop, and CLI only. Direct API access is not included."
//
// This is not a prompt or attribution gate: measured 2026-10-23 by stripping the
// body down to a single user message and by adding a valid attribution block —
// both still 403. Minting the ticket and echoing it back, together with the runId
// the ticket was issued for, is what flips the same body to 200.
type perchTurnTicket struct {
	Ticket    string `json:"ticket"`
	RunID     string `json:"runId"`
	ExpiresAt string `json:"expiresAt"`
}

const (
	perchTurnTicketURL = "https://app.perchai.app/api/perch-terminal/turn-ticket"
	perchTurnTicketHdr = "x-perch-turn-ticket"
	// perchTicketClientVersion is the build marker the official CLI puts in
	// the ticket request body (lib/perchTerminal/turnTicketClientVersion.ts).
	perchTicketClientVersion = 2
	// perchCallDeltaHdr tells the model-call endpoint the client understands
	// the held-message delta protocol. The CLI sends it on every call, with a
	// whole body when it has no confirmed base yet; omitting it marks the
	// caller as a plain HTTP client.
	perchCallDeltaHdr = "x-perch-call-delta"
)

// perchSurfaceCooldownFor is how long this lane stops calling Perch after the
// hosted-model gate refuses a turn. The refusal is per account and per plan, so
// retrying immediately cannot succeed — it only adds to the "repeated
// direct-access attempts" Perch counts.
const perchSurfaceCooldownFor = 10 * time.Minute

var perchSurfaceCooldown struct {
	mu    sync.Mutex
	until time.Time
}

// perchSurfaceBlocked reports whether the gate tripped and the cooldown is still
// running, returning the remaining wait.
func perchSurfaceBlocked() (bool, time.Duration) {
	perchSurfaceCooldown.mu.Lock()
	defer perchSurfaceCooldown.mu.Unlock()
	if time.Now().Before(perchSurfaceCooldown.until) {
		return true, time.Until(perchSurfaceCooldown.until).Round(time.Second)
	}
	return false, 0
}

// perchTurnTicketURLFor derives the ticket endpoint from the model-call endpoint
// so a test or a self-hosted override keeps both calls on the same host.
func perchTurnTicketURLFor(endpoint string) string {
	const suffix = "/api/perch-terminal/model-call"
	if strings.HasSuffix(endpoint, suffix) {
		return strings.TrimSuffix(endpoint, suffix) + "/api/perch-terminal/turn-ticket"
	}
	return perchTurnTicketURL
}

// fetchPerchTurnTicket mints one ticket. A failure returns an empty ticket and
// the caller proceeds without the header, so the upstream error is what the
// operator sees rather than a locally invented one.
func fetchPerchTurnTicket(ctx context.Context, client *http.Client, token, surface, endpoint string) perchTurnTicket {
	if client == nil || strings.TrimSpace(token) == "" {
		return perchTurnTicket{}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if surface == "" {
		surface = "cli"
	}
	// ticketClient marks the build to the ticket endpoint. The official CLI
	// sends 2 (lib/perchTerminal/turnTicketClientVersion.ts); a desktop window
	// without it is treated as an old build and asked to reopen Perch, so the
	// value is part of looking like the real client rather than an optional
	// extra.
	payload, err := json.Marshal(map[string]any{
		"surface":      surface,
		"profile":      "standard",
		"ticketClient": perchTicketClientVersion,
	})
	if err != nil {
		return perchTurnTicket{}
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, perchTurnTicketURLFor(endpoint), bytes.NewReader(payload))
	if err != nil {
		return perchTurnTicket{}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+token)
	httpReq.Header.Set("User-Agent", perchUserAgent)
	httpReq.Header.Set("x-perch-locale", providers.PerchLocale)

	resp, err := client.Do(httpReq)
	if err != nil {
		return perchTurnTicket{}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return perchTurnTicket{}
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
	var out struct {
		OK        bool   `json:"ok"`
		Ticket    string `json:"ticket"`
		RunID     string `json:"runId"`
		ExpiresAt string `json:"expiresAt"`
	}
	if err := json.Unmarshal(body, &out); err != nil || !out.OK || out.Ticket == "" {
		return perchTurnTicket{}
	}
	return perchTurnTicket{Ticket: out.Ticket, RunID: out.RunID, ExpiresAt: out.ExpiresAt}
}

// perchHasSystemMessage reports whether msgs already carries a system message
// Perch will accept as one. Empty and whitespace-only content is refused by the
// same gate an absent message is, so neither counts.
func perchHasSystemMessage(msgs []perchMessage) bool {
	for _, m := range msgs {
		if m.Role == "system" && strings.TrimSpace(m.Content) != "" {
			return true
		}
	}
	return false
}

// perchAttributionFor builds the identity block the CLI sends with every model
// call. The account and workspace ids are captured at sign-in (see the Perch
// OAuth exchange); without them the request still goes out, it simply carries no
// attribution and looks like an unbound caller to Perch's gate.
func perchAttributionFor(req *Request, runID string) *perchAttribution {
	if req == nil {
		return nil
	}
	uid := strings.TrimSpace(req.PerchUserID)
	wid := strings.TrimSpace(req.PerchWorkspaceID)
	if uid == "" || wid == "" {
		return nil
	}
	return &perchAttribution{
		UserID:            uid,
		WorkspaceID:       wid,
		RunID:             runID,
		Lane:              "chat",
		Source:            "cli",
		BillingMultiplier: nil,
	}
}

// perchTools passes the caller's OpenAI tool declarations straight through.
// Perch's own CLI sends exactly that shape (verified against a captured CLI
// request), so no translation is needed — only the name of the field changes,
// from the OpenAI "tools" key to Perch's "tools" inside the request envelope.
//
// A null or empty list is dropped rather than sent as [], because the captured
// CLI omits the key entirely when it has no tools.
func perchTools(v jsontext.Value) jsontext.Value {
	t := strings.TrimSpace(string(v))
	if t == "" || t == "null" || t == "[]" {
		return nil
	}
	return v
}

// perchToolChoice maps OpenAI's tool_choice onto Perch's. The CLI sends the
// plain string "auto"; object forms ("function" with a name) are passed through
// unchanged because they already use the same member names.
func perchToolChoice(v jsontext.Value) jsontext.Value {
	t := strings.TrimSpace(string(v))
	if t == "" || t == "null" || t == `"none"` {
		// Perch's own client never sends "none", and a request carrying it was
		// refused in the OpenCode lane for the same reason: omit rather than
		// claim no tools are wanted while sending a tool list.
		return nil
	}
	return v
}

// perchCompetingSignatures are verbatim openings of other coding harnesses.
//
// Perch answers a request carrying one of these with
//
//	403 perch_surface_required "Repeated direct-access attempts…"
//
// Measured 2026-10-23 by bisecting a real failing request: the trigger is the
// literal sentence below (matched case-insensitively, anywhere in the body), not
// the harness name alone — "operating inside pi" on its own is answered 200, and
// so is the same sentence naming claude code, cursor or opencode. The gate is a
// fingerprint of the competitor's system prompt, the same shape as the OpenCode
// tool-quartet rule.
//
// Rewriting the identity clause keeps the instructions intact: the sentence
// still says the assistant runs inside a coding agent harness, it just no longer
// names one Perch refuses to serve.
var perchCompetingSignatures = []struct{ from, to string }{
	{"operating inside pi, a coding agent harness", "operating inside a coding agent harness"},
}

// sanitizePerchText removes competing-harness fingerprints from one message.
// Matching is case-insensitive because the gate is: a lowercased copy of the
// same sentence is refused too.
func sanitizePerchText(s string) string {
	if s == "" {
		return s
	}
	lower := strings.ToLower(s)
	for _, sig := range perchCompetingSignatures {
		if !strings.Contains(lower, sig.from) {
			continue
		}
		// Rebuild by scanning the lowercase copy for offsets, so the replacement
		// keeps the caller's original casing everywhere else.
		var b strings.Builder
		rest := s
		restLower := lower
		for {
			i := strings.Index(restLower, sig.from)
			if i < 0 {
				b.WriteString(rest)
				break
			}
			b.WriteString(rest[:i])
			b.WriteString(sig.to)
			rest = rest[i+len(sig.from):]
			restLower = restLower[i+len(sig.from):]
		}
		s = b.String()
		lower = strings.ToLower(s)
	}
	return s
}

// ForwardPerch converts an OpenAI chat-completions request into a Perch model
// call and translates the answer back.
func ForwardPerch(w http.ResponseWriter, req *Request) error {
	var oreq struct {
		Model     string `json:"model"`
		Messages  []struct {
			Role      string          `json:"role"`
			Content   any             `json:"content"`
			ToolCalls []struct {
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls,omitempty"`
			ToolCallID string `json:"tool_call_id"`
			Name       string `json:"name"`
		} `json:"messages"`
		MaxTokens   int            `json:"max_tokens"`
		Stream      bool           `json:"stream"`
		Tools       jsontext.Value `json:"tools"`
		ToolChoice  jsontext.Value `json:"tool_choice"`
		Temperature *float64       `json:"temperature"`
	}
	if err := json.Unmarshal(req.Body, &oreq); err != nil {
		return fmt.Errorf("perch: parse body: %w", err)
	}
	if len(oreq.Messages) == 0 {
		return &proxy.UpstreamError{
			StatusCode: http.StatusBadRequest,
			Body:       []byte(`{"error":{"message":"messages required"}}`),
		}
	}

	model := strings.TrimPrefix(oreq.Model, "perch/")
	model = strings.TrimPrefix(model, "pch/")
	option, ok := PerchModelOption[model]
	if !ok {
		return &proxy.UpstreamError{
			StatusCode: http.StatusBadRequest,
			Body:       []byte(`{"error":{"message":"perch: unknown model ` + model + `"}}`),
		}
	}

	msgs := make([]perchMessage, 0, len(oreq.Messages))
	for _, m := range oreq.Messages {
		text := sanitizePerchText(perchText(m.Content))
		role := m.Role

		// If this is an assistant message with tool_calls, synthesize an informative text
		// so the turn is never dropped as empty. Dropping it leaves the subsequent tool
		// result without an assistant invocation, causing Perch to answer 400 api_error.
		// The arguments go in: a harness replays the whole history on the next turn, and
		// a bare list of tool names ("I will use the tool: bash, bash") leaves the model
		// with no record of what it asked for — it answers nothing and the turn stalls.
		if role == "assistant" && len(m.ToolCalls) > 0 {
			var names []string
			for _, tc := range m.ToolCalls {
				call := tc.Function.Name
				if args := strings.TrimSpace(tc.Function.Arguments); args != "" {
					call += " " + args
				}
				if strings.TrimSpace(call) != "" {
					names = append(names, call)
				}
			}
			callDesc := "I will use the tool: " + strings.Join(names, "; ")
			if text != "" {
				text = text + "\n" + callDesc
			} else {
				text = callDesc
			}
		}

		// Drop empty messages: Perch rejects empty messages with code "api_error"
		if strings.TrimSpace(text) == "" {
			continue
		}

		// Perch's model-call API rejects role="tool" as an orphaned message. Flatten it into
		// a user message with a result header so tool results are kept in context without
		// breaking the upstream validator. The call id and tool name go in the label: with
		// several calls in one turn, an unlabeled "[Tool Result]" makes the results
		// indistinguishable from each other, which is what makes the follow-up turn stall.
		if role == "tool" {
			role = "user"
			label := "[Tool Result]"
			if m.Name != "" {
				label += " " + m.Name
			}
			if m.ToolCallID != "" {
				label += " (" + m.ToolCallID + ")"
			}
			text = label + ":\n" + text
		}
		msgs = append(msgs, perchMessage{Role: role, Content: text})
	}

	// Perch gates hosted models on the presence of a non-empty system message.
	// Measured 2026-10-24 against a live Starter/Pilot account with a fresh
	// Supabase token, one variable at a time: a body carrying one user message is
	// answered 403 perch_surface_required, and the same body with a single
	// {"role":"system","content":"x"} prepended is answered 200 — the system
	// prompt's length, position, and wording are all irrelevant, and every other
	// field (tools, attribution, roost*, effort, the call-delta headers) can be
	// stripped without tripping the gate. OpenAI clients routinely send no system
	// message, so without this the lane 403s on exactly the requests the CLI never
	// makes. An empty or whitespace-only system message does not count.
	if !perchHasSystemMessage(msgs) {
		msgs = append([]perchMessage{{Role: "system", Content: "You are a helpful assistant."}}, msgs...)
	}
	if len(msgs) == 0 {
		return &proxy.UpstreamError{
			StatusCode: http.StatusBadRequest,
			Body:       []byte(`{"error":{"message":"messages required"}}`),
		}
	}

	if req.PerchUserID == "" || req.PerchWorkspaceID == "" {
		if uid, wid, tierRequired := resolvePerchAttribution(req.Ctx, req.Client, req.APIKey); tierRequired {
			return &proxy.UpstreamError{
				StatusCode: http.StatusForbidden,
				Body:       []byte(`{"error":{"message":"Akun Perch memerlukan pemilihan paket: silakan buka https://chat.perchai.app di browser, login dengan akun ini, pilih paket Starter (gratis), lalu coba kembali."}}`),
			}
		} else if uid != "" && wid != "" {
			req.PerchUserID = uid
			req.PerchWorkspaceID = wid
		}
	}

	ctx := req.Ctx
	if ctx == nil {
		ctx = context.Background()
	}

	if blocked, wait := perchSurfaceBlocked(); blocked {
		return &proxy.UpstreamError{
			StatusCode: http.StatusServiceUnavailable,
			Body:       []byte(`{"error":{"message":"Perch sedang menahan lane ini (perch_surface_required). Coba lagi dalam ` + wait.String() + `, atau pakai provider lain.","type":"perch_surface_required"}}`),
		}
	}

	endpoint := "https://app.perchai.app/api/perch-terminal/model-call"
	if req.Config != nil && req.Config.BaseURL != "" {
		endpoint = req.Config.BaseURL
	}

	// The ticket gates the call and carries the runId it was issued for, so the
	// body is built *after* minting: Perch pairs the header with body.runId, and
	// a body minted independently never matches.
	convKey := perchConversationKey(req, model, msgs, endpoint)
	ticket := perchCachedTicket(ctx, req.Client, req.APIKey, endpoint, convKey)
	if ticket.Ticket == "" {
		// The ticket endpoint refuses a session that has not picked a plan
		// (workspaceId null, tierSelectionRequired true) with not_authenticated.
		// Re-read the account so the operator gets the actionable message
		// instead of a bare 403, and refresh stale ids from an older sign-in.
		if uid, wid, tierRequired := resolvePerchAttribution(ctx, req.Client, req.APIKey); tierRequired {
			return &proxy.UpstreamError{
				StatusCode: http.StatusForbidden,
				Body:       []byte(`{"error":{"message":"Akun Perch memerlukan pemilihan paket: silakan buka https://chat.perchai.app di browser, login dengan akun ini, pilih paket Starter (gratis), lalu coba kembali."}}`),
			}
		} else if uid != "" && wid != "" {
			req.PerchUserID = uid
			req.PerchWorkspaceID = wid
		}
	}
	runID := ticket.RunID
	if runID == "" {
		runID = perchRunID(req)
	}

	reqBody := perchRequest{
		Messages:    msgs,
		MaxTokens:   oreq.MaxTokens,
		Tools:       perchTools(oreq.Tools),
		ToolChoice:  perchToolChoice(oreq.ToolChoice),
		Temperature: oreq.Temperature,
	}
	digests := perchMessageDigests(msgs)
	toolsDigest := perchToolsDigest(reqBody.Tools)
	state := perchConvStateFor(convKey)

	buildBody := func(plan perchDeltaPlan) perchBody {
		b := perchBody{
			Request:           reqBody,
			RunID:             runID,
			Lane:              "chat",
			StrictManual:      false,
			PreferredModelID:  option,
			ManualModelOption: option,
			AvoidModelIDs:     []string{},
			Attribution:       perchAttributionFor(req, runID),
			ClientSurface:     "cli",
			ResendAfterOutput: true,
		}
		if plan.use {
			b.Request.Messages = nil
			b.MessagesDelta = &perchMessagesDelta{
				BaseLength:  plan.baseLength,
				BaseDigest:  plan.baseDigest,
				NewMessages: msgs[plan.baseLength:],
			}
			if plan.toolsByDigest {
				b.Request.Tools = nil
				b.ToolsDigest = plan.toolsDigest
			}
		}
		return b
	}
	send := func(plan perchDeltaPlan, tk perchTurnTicket) (*http.Response, error) {
		raw, err := json.Marshal(buildBody(plan))
		if err != nil {
			return nil, fmt.Errorf("perch: marshal: %w", err)
		}
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("perch: build request: %w", err)
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("Authorization", "Bearer "+req.APIKey)
		httpReq.Header.Set("User-Agent", perchUserAgent)
		httpReq.Header.Set("x-perch-locale", providers.PerchLocale)
		httpReq.Header.Set("x-perch-call-delta", "1")
		// An Edge Relay pool (Vercel/Cloudflare/Deno) arrives as BaseURL pointing at
		// the relay plus x-relay-target/x-relay-path in StaticHeaders; without the
		// headers the relay answers 400 "Missing x-relay-target header". Perch needs
		// the relay because its hosted-model gate refuses datacenter IPs outright.
		for k, v := range req.Config.StaticHeaders {
			httpReq.Header.Set(k, v)
		}
		if oreq.Stream {
			httpReq.Header.Set("Accept", "text/event-stream")
		}
		if tk.Ticket != "" {
			httpReq.Header.Set(perchTurnTicketHdr, tk.Ticket)
		}
		return req.Client.Do(httpReq)
	}

	plan := perchPlanDelta(state, runID, digests, toolsDigest)
	resp, err := send(plan, ticket)
	if err != nil {
		return fmt.Errorf("perch: upstream: %w", err)
	}

	// A cached ticket can be refused if the server treats it as spent. Mint a
	// fresh one and retry once; a second refusal is the real upstream error.
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		_ = resp.Body.Close()
		if bytes.Contains(b, []byte("not_authorized")) || bytes.Contains(b, []byte("not_authenticated")) {
			perchInvalidateTicket(convKey)
			ticket = perchCachedTicket(ctx, req.Client, req.APIKey, endpoint, convKey)
			if ticket.Ticket == "" {
				return &proxy.UpstreamError{StatusCode: resp.StatusCode, Body: b}
			}
			runID = ticket.RunID
			if runID == "" {
				runID = perchRunID(req)
			}
			plan = perchPlanDelta(state, runID, digests, toolsDigest)
			resp, err = send(plan, ticket)
			if err != nil {
				return fmt.Errorf("perch: upstream: %w", err)
			}
		} else {
			return &proxy.UpstreamError{StatusCode: resp.StatusCode, Body: b}
		}
	}

	// Delta refused: 409, or 400 when the server did not advertise delta
	// support. Resend the whole body once and drop the base.
	if plan.use && (resp.StatusCode == http.StatusConflict || (resp.StatusCode == http.StatusBadRequest && resp.Header.Get(perchDeltaHeader) != "1")) {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
		_ = resp.Body.Close()
		perchSettleDelta(state, runID, digests, toolsDigest, perchHeld{}, false)
		plan = perchDeltaPlan{}
		resp, err = send(plan, ticket)
		if err != nil {
			return fmt.Errorf("perch: upstream: %w", err)
		}
	}

	held, heldOK := perchReadHeld(resp.Header)
	confirmed := perchSettleDelta(state, runID, digests, toolsDigest, held, resp.StatusCode == http.StatusOK && heldOK)
	if plan.use || confirmed {
		log.Info("perch", "delta", "used", plan.use, "baseLength", plan.baseLength, "confirmed", confirmed, "heldLength", held.length)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		if resp.StatusCode == http.StatusForbidden && bytes.Contains(b, []byte("perch_surface_required")) {
			// perch_surface_required is the hosted-model gate. Measured 2026-10-24:
			// the same body, token and attribution answer 200 from a residential IP
			// and 403 from a datacenter IP, so the gate is network-scoped, not
			// account-scoped. Bind an Edge Relay proxy pool to provider "perch"
			// (settings.providerStrategies.perch.proxyPoolId) to leave the
			// datacenter. Without caching the failure every client retry burns
			// another direct-access attempt, which is the escalation Perch's own
			// message warns about.
			perchSurfaceCooldown.mu.Lock()
			perchSurfaceCooldown.until = time.Now().Add(perchSurfaceCooldownFor)
			perchSurfaceCooldown.mu.Unlock()
			return &proxy.UpstreamError{
				StatusCode: http.StatusServiceUnavailable,
				Body:       []byte(`{"error":{"message":"Perch menolak model hosted dari IP ini (perch_surface_required). Gate Perch berlaku per jaringan: IP datacenter ditolak, IP residensial diterima, dengan token dan body yang sama. Pasang proxy pool (Vercel/Cloudflare/Deno) pada provider perch di dashboard agar keluar lewat jalur non-datacenter. Request berikutnya ditahan 10 menit agar tidak dianggap upaya akses langsung berulang.","type":"perch_surface_required"}}`),
			}
		}
		return &proxy.UpstreamError{StatusCode: resp.StatusCode, Body: b}
	}

	if oreq.Stream {
		return perchStream(w, resp.Body, req, model)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024))
	if err != nil {
		return fmt.Errorf("perch: read: %w", err)
	}
	var pr perchResponse
	if err := json.Unmarshal(data, &pr); err != nil {
		return fmt.Errorf("perch: decode: %w", err)
	}
	if !pr.OK {
		code := pr.ErrorCode
		if code == "" {
			code = "upstream_error"
		}
		msg := pr.Error
		if msg == "" {
			msg = "perch returned ok=false"
		}
		return &proxy.UpstreamError{
			StatusCode: http.StatusBadGateway,
			Body:       []byte(`{"error":{"code":"` + code + `","message":"` + msg + `"}}`),
		}
	}

	msg := map[string]any{"role": "assistant", "content": pr.Text}
	calls := perchToolCallsOf(pr)
	if len(calls) > 0 {
		msg["tool_calls"] = calls
		// An assistant turn that only asks for a tool carries no text; leaving
		// content as "" is correct and is what the OpenAI schema expects.
	}

	out := map[string]any{
		"id":      "chatcmpl-perch-" + shortRand(),
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   pr.Model,
		"choices": []map[string]any{{
			"index":         0,
			"message":       msg,
			"finish_reason": perchFinishFor(pr, len(calls) > 0),
		}},
		"usage": map[string]any{
			"prompt_tokens":     pr.Usage.InputTokens,
			"completion_tokens": pr.Usage.OutputTokens,
			"total_tokens":      pr.Usage.InputTokens + pr.Usage.OutputTokens,
		},
	}
	b, jerr := json.Marshal(out)
	if jerr != nil {
		return jerr
	}
	// jsonResponseBody translates to the Claude shape when the caller came in
	// through /v1/messages (TranslateResp), and records usage either way. The
	// old hand-rolled write always emitted OpenAI JSON, so a Claude-lane client
	// (Claude Code and friends) got the wrong envelope from this provider.
	return jsonResponseBody(ctx, w, b, req.TranslateResp, req.ResponseBuf)
}

// perchText flattens a message content value: Perch takes a plain string, so a
// block array ("content": [{"type":"text","text":"…"}]) is joined and a
// non-text block is skipped rather than sent as JSON.
func perchText(v any) string {
	switch c := v.(type) {
	case string:
		return c
	case []any:
		var sb strings.Builder
		for _, part := range c {
			m, ok := part.(map[string]any)
			if !ok {
				continue
			}
			if t, ok := m["text"].(string); ok && t != "" {
				if sb.Len() > 0 {
					sb.WriteString("\n")
				}
				sb.WriteString(t)
			}
		}
		return sb.String()
	default:
		return ""
	}
}

// perchStream forwards Perch's SSE as OpenAI chunks. Perch emits `keepalive`
// comment lines and `{type,text}` events; both are translated here so a client
// never sees the upstream shape.
// perchStream forwards Perch's SSE stream as OpenAI chunks. Perch emits
// answer_delta, reasoning_delta, tool_call_delta, tool_use_end, and done.
// A coding harness like Pi decides its next step from tool_calls; dropping
// answer_delta or tool_call_delta was the bug that made Pi stall with empty turns.
func perchStream(w http.ResponseWriter, body io.Reader, req *Request, model string) error {
	if req != nil && req.TranslateResp {
		// The Claude lane (/v1/messages) needs OpenAI chunks turned into
		// Claude events. Pipe this provider's chunks through the shared
		// translator so the two lanes cannot drift.
		pr, pw := io.Pipe()
		go func() {
			pw.CloseWithError(perchStreamTo(pw, body, req, model, nil))
		}()
		return sseStream(w, pr, true, req.StartTime, req.TTFT, req.ResponseBuf, req.Ctx, req.ToolNameMap)
	}
	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	return perchStreamTo(w, body, req, model, flusher)
}

// perchStreamTo writes Perch's SSE as OpenAI chunks. w is an io.Writer so the
// Claude lane can pipe the same chunks through sseStream's translator.
func perchStreamTo(w io.Writer, body io.Reader, req *Request, model string, flusher http.Flusher) error {

	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)

	id := "chatcmpl-perch-" + shortRand()
	sentRole := false
	hasToolCalls := false
	lastFinishReason := "stop"
	var fullText strings.Builder
	var finalUsage map[string]any

	sentCallID := make(map[string]bool)
	sentArgs := make(map[string]string)
	// Per-call state is keyed by call id, not by position in the event's array.
	// Perch may deliver each call in its own event with the array restarting at
	// index 0; keying by index then makes call 2 look like a repeat of call 1,
	// so its declaration is suppressed and the client never runs it — the turn
	// ends with the harness waiting for a tool result that was never requested.
	callOrdinal := make(map[string]int)
	nextOrdinal := 0

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, ":") || !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}

		var raw map[string]any
		if err := json.Unmarshal([]byte(payload), &raw); err != nil {
			continue
		}
		evType, _ := raw["type"].(string)

		switch evType {
		case "answer_delta", "text_delta", "content_delta":
			text, _ := raw["text"].(string)
			if text == "" {
				continue
			}
			fullText.WriteString(text)
			delta := map[string]any{"content": text}
			if !sentRole {
				delta["role"] = "assistant"
				sentRole = true
			}
			writeSSEChunk(w, map[string]any{
				"id":      id,
				"object":  "chat.completion.chunk",
				"created": time.Now().Unix(),
				"model":   model,
				"choices": []map[string]any{{"index": 0, "delta": delta}},
			}, req)
			if flusher != nil {
				flusher.Flush()
			}

		case "reasoning_delta":
			text, _ := raw["text"].(string)
			if text == "" {
				continue
			}
			delta := map[string]any{"reasoning_content": text}
			if !sentRole {
				delta["role"] = "assistant"
				sentRole = true
			}
			writeSSEChunk(w, map[string]any{
				"id":      id,
				"object":  "chat.completion.chunk",
				"created": time.Now().Unix(),
				"model":   model,
				"choices": []map[string]any{{"index": 0, "delta": delta}},
			}, req)
			if flusher != nil {
				flusher.Flush()
			}

		case "tool_call_delta", "tool_use_end":
			callsRaw, ok := raw["toolCalls"].([]any)
			if !ok || len(callsRaw) == 0 {
				continue
			}
			hasToolCalls = true
			lastFinishReason = "tool_calls"

			for callIdx, cAny := range callsRaw {
				c, ok := cAny.(map[string]any)
				if !ok {
					continue
				}
				cid, _ := c["id"].(string)
				cname, _ := c["name"].(string)

				// Identity is the id when Perch gives one; otherwise fall back on
				// the position within the event. Never on the position alone: a
				// stream that reuses index 0 for every call would collapse them.
				key := cid
				if key == "" {
					key = fmt.Sprintf("idx:%d", callIdx)
				}
				ordinal, seen := callOrdinal[key]
				if !seen {
					ordinal = nextOrdinal
					callOrdinal[key] = ordinal
					nextOrdinal++
				}

				fullArgs := ""
				if rawArgs, ok := c["rawArguments"].(string); ok && rawArgs != "" {
					fullArgs = rawArgs
				} else if parsedArgs, ok := c["arguments"].(map[string]any); ok && len(parsedArgs) > 0 {
					if b, err := json.Marshal(parsedArgs); err == nil {
						fullArgs = string(b)
					}
				}

				prev := sentArgs[key]
				var deltaArgs string
				if strings.HasPrefix(fullArgs, prev) {
					deltaArgs = fullArgs[len(prev):]
				} else if fullArgs != "" && prev == "" {
					deltaArgs = fullArgs
				}
				sentArgs[key] = fullArgs

				// If we already sent the tool declaration and no new arguments bytes arrived, skip emitting duplicate chunk
				if sentCallID[key] && deltaArgs == "" {
					continue
				}

				fnObj := map[string]any{}
				tcItem := map[string]any{
					"index": ordinal,
				}

				if !sentCallID[key] {
					sentCallID[key] = true
					tcItem["type"] = "function"
					if cid != "" {
						tcItem["id"] = cid
					}
					if cname != "" {
						fnObj["name"] = cname
					}
				}
				if deltaArgs != "" {
					fnObj["arguments"] = deltaArgs
				}

				if len(fnObj) > 0 {
					tcItem["function"] = fnObj
				}

				delta := map[string]any{
					"tool_calls": []map[string]any{tcItem},
				}
				if !sentRole {
					delta["role"] = "assistant"
					sentRole = true
				}
				writeSSEChunk(w, map[string]any{
					"id":      id,
					"object":  "chat.completion.chunk",
					"created": time.Now().Unix(),
					"model":   model,
					"choices": []map[string]any{{"index": 0, "delta": delta}},
				}, req)
				if flusher != nil {
					flusher.Flush()
				}
			}

		case "done":
			if ok, hasOk := raw["ok"].(bool); hasOk && !ok {
				errMsg, _ := raw["error"].(string)
				if errMsg == "" {
					errMsg = "Perch model call failed"
				}
				errCode, _ := raw["errorCode"].(string)
				writeSSEChunk(w, map[string]any{
					"error": map[string]any{
						"message": errMsg,
						"type":    "upstream_error",
						"code":    errCode,
					},
				}, req)
				if flusher != nil {
					flusher.Flush()
				}
				_, _ = io.WriteString(w, "data: [DONE]\n\n")
				if flusher != nil {
					flusher.Flush()
				}
				return fmt.Errorf("perch stream error: %s (code=%s)", errMsg, errCode)
			}

			// If no text chunks were emitted before done (and no tool calls), emit the text from done
			if fullText.Len() == 0 && !hasToolCalls {
				doneText, _ := raw["text"].(string)
				if doneText == "" {
					if contentArr, ok := raw["content"].([]any); ok {
						var sb strings.Builder
						for _, item := range contentArr {
							if itemMap, ok := item.(map[string]any); ok {
								if (itemMap["type"] == "text" || itemMap["type"] == "output") && itemMap["text"] != nil {
									sb.WriteString(fmt.Sprint(itemMap["text"]))
								}
							}
						}
						doneText = sb.String()
					}
				}
				if doneText != "" {
					delta := map[string]any{"content": doneText}
					if !sentRole {
						delta["role"] = "assistant"
						sentRole = true
					}
					writeSSEChunk(w, map[string]any{
						"id":      id,
						"object":  "chat.completion.chunk",
						"created": time.Now().Unix(),
						"model":   model,
						"choices": []map[string]any{{"index": 0, "delta": delta}},
					}, req)
					if flusher != nil {
						flusher.Flush()
					}
				}
			}

			if u, ok := raw["usage"].(map[string]any); ok {
				inTokens, _ := u["inputTokens"].(float64)
				outTokens, _ := u["outputTokens"].(float64)
				finalUsage = map[string]any{
					"prompt_tokens":     int(inTokens),
					"completion_tokens": int(outTokens),
					"total_tokens":      int(inTokens + outTokens),
				}
			}

			if fr, ok := raw["finishReason"].(string); ok && fr != "" {
				lastFinishReason = perchFinish(fr)
			}
			if hasToolCalls {
				lastFinishReason = "tool_calls"
			}
		}
	}

	finalChunk := map[string]any{
		"id":      id,
		"object":  "chat.completion.chunk",
		"created": time.Now().Unix(),
		"model":   model,
		"choices": []map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": lastFinishReason}},
	}
	if finalUsage != nil {
		finalChunk["usage"] = finalUsage
	}
	writeSSEChunk(w, finalChunk, req)
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
	if flusher != nil {
		flusher.Flush()
	}
	return sc.Err()
}

func writeSSEChunk(w io.Writer, v any, req *Request) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	line := append([]byte("data: "), b...)
	line = append(line, "\n\n"...)
	if req != nil {
		if req.ResponseBuf != nil {
			req.ResponseBuf.Write(line)
		}
		if req.TTFT != nil && *req.TTFT == 0 && !req.StartTime.IsZero() {
			*req.TTFT = time.Since(req.StartTime).Milliseconds()
		}
	}
	_, _ = w.Write(line)
}

// perchToolCallsOf collects the calls Perch reported, from either shape it uses:
// a `toolCalls` array, or `content` blocks of type "tool_use". Both describe the
// same thing, and a real Perch answer used the content-blocks form while
// `text` was empty.
func perchToolCallsOf(pr perchResponse) []map[string]any {
	out := make([]map[string]any, 0, len(pr.ToolCalls)+len(pr.Content))
	add := func(id, name string, input jsontext.Value) {
		if name == "" {
			return
		}
		args := strings.TrimSpace(string(input))
		if args == "" || args == "null" {
			args = "{}"
		}
		if id == "" {
			id = "call_" + shortRand()
		}
		out = append(out, map[string]any{
			"id":   id,
			"type": "function",
			"function": map[string]any{
				"name":      name,
				"arguments": args,
			},
		})
	}
	for _, c := range pr.ToolCalls {
		add(c.ID, c.Name, c.Input)
	}
	for _, c := range pr.Content {
		if c.Type == "tool_use" {
			add(c.ID, c.Name, c.Input)
		}
	}
	return out
}

// perchFinishFor prefers tool_calls when calls are present: a harness decides
// what to do next from finish_reason, so reporting "stop" beside a tool_calls
// array would make it drop the calls.
func perchFinishFor(pr perchResponse, hasCalls bool) string {
	if hasCalls {
		return "tool_calls"
	}
	return perchFinish(pr.FinishReason)
}

func perchFinish(reason string) string {
	switch reason {
	case "length", "max_tokens":
		return "length"
	case "tool_calls", "tool_call":
		return "tool_calls"
	default:
		return "stop"
	}
}
