package executor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	json "encoding/json/v2"
	jsontext "encoding/json/jsontext"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Perch's held-message delta protocol, reverse-engineered from perchai-cli
// 2.4.150 (features/perchTerminal/runtime/modelCallDeltaClient.ts).
//
// The CLI sends x-perch-call-delta: 1 on every model call. Once the server has
// confirmed a base (response headers x-perch-call-held-length/-digest/-tools),
// the next call carries only the messages past that base in messagesDelta,
// keyed by the same runId. A plain HTTP caller that always resends the whole
// history is a fingerprint of a non-CLI client.
const (
	perchDeltaHeader      = "x-perch-call-delta"
	perchHeldLengthHeader = "x-perch-call-held-length"
	perchHeldDigestHeader = "x-perch-call-held-digest"
	perchHeldToolsHeader  = "x-perch-call-held-tools"

	perchDeltaFreshFor  = 9 * time.Minute
	perchConvStateLimit = 256
)

// perchConvState is the per-conversation state that makes a run look like one
// CLI run: a cached ticket/runId (reused while it lives) and the last base the
// server confirmed for that run.
type perchConvState struct {
	mu            sync.Mutex
	ticket        perchTurnTicket
	ticketExpires time.Time

	runID          string
	messageDigests []string
	toolsDigest    string
	digest         string
	confirmedAt    time.Time
}

var perchConvStates = struct {
	mu sync.Mutex
	m  map[string]*perchConvState
}{m: map[string]*perchConvState{}}

func perchConvStateFor(key string) *perchConvState {
	perchConvStates.mu.Lock()
	defer perchConvStates.mu.Unlock()
	if s := perchConvStates.m[key]; s != nil {
		return s
	}
	if len(perchConvStates.m) >= perchConvStateLimit {
		for k := range perchConvStates.m {
			delete(perchConvStates.m, k)
			break
		}
	}
	s := &perchConvState{}
	perchConvStates.m[key] = s
	return s
}

// perchConversationKey identifies the conversation a request belongs to. The
// handler's session id is preferred; without one, the first message plus the
// credential and model is the best stable key available.
func perchConversationKey(req *Request, model string, msgs []perchMessage, endpoint string) string {
	h := sha256.New()
	if req != nil {
		h.Write([]byte(req.APIKey))
		h.Write([]byte{0})
	}
	h.Write([]byte(endpoint))
	h.Write([]byte{0})
	if req != nil && strings.TrimSpace(req.SessionID) != "" {
		h.Write([]byte("s:"))
		h.Write([]byte(strings.TrimSpace(req.SessionID)))
		return "s:" + hex.EncodeToString(h.Sum(nil)[:8])
	}
	h.Write([]byte(model))
	if len(msgs) > 0 {
		h.Write([]byte{0})
		h.Write([]byte(msgs[0].Role))
		h.Write([]byte{0})
		h.Write([]byte(msgs[0].Content))
	}
	return "c:" + hex.EncodeToString(h.Sum(nil)[:8])
}

// perchCachedTicket returns the conversation's live ticket, minting a new one
// when it is missing or about to expire. A new runId clears the delta base,
// because the server's held messages belong to the old run.
func perchCachedTicket(ctx context.Context, client *http.Client, token, endpoint, key string) perchTurnTicket {
	s := perchConvStateFor(key)
	now := time.Now()
	s.mu.Lock()
	if s.ticket.Ticket != "" && now.Before(s.ticketExpires) {
		t := s.ticket
		s.mu.Unlock()
		return t
	}
	s.mu.Unlock()

	t := fetchPerchTurnTicket(ctx, client, token, "cli", endpoint)
	if t.Ticket == "" {
		return t
	}
	exp := now.Add(4 * time.Minute)
	if t.ExpiresAt != "" {
		if parsed, err := time.Parse(time.RFC3339, t.ExpiresAt); err == nil {
			exp = parsed
		}
	}
	s.mu.Lock()
	if s.ticket.RunID != t.RunID {
		s.runID = t.RunID
		s.messageDigests = nil
		s.toolsDigest = ""
		s.digest = ""
		s.confirmedAt = time.Time{}
	}
	s.ticket = t
	s.ticketExpires = exp
	s.mu.Unlock()
	return t
}

func perchInvalidateTicket(key string) {
	s := perchConvStateFor(key)
	s.mu.Lock()
	s.ticket = perchTurnTicket{}
	s.ticketExpires = time.Time{}
	s.mu.Unlock()
}

// perchMessageDigests hashes each message the way the CLI does: SHA-256 of the
// message's JSON serialization.
func perchMessageDigests(msgs []perchMessage) []string {
	out := make([]string, len(msgs))
	for i, m := range msgs {
		b, _ := json.Marshal(m)
		sum := sha256.Sum256(b)
		out[i] = hex.EncodeToString(sum[:])
	}
	return out
}

// perchToolsDigest hashes the tools array, canonicalised so whitespace in the
// caller's JSON does not change the digest.
func perchToolsDigest(v jsontext.Value) string {
	t := strings.TrimSpace(string(v))
	if t == "" || t == "null" || t == "[]" {
		return ""
	}
	var decoded any
	if err := json.Unmarshal([]byte(t), &decoded); err == nil {
		if b, err := json.Marshal(decoded); err == nil {
			t = string(b)
		}
	}
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

// perchPrefixDigest is the digest the server reports for a held prefix: SHA-256
// of the concatenated per-message digests.
func perchPrefixDigest(digests []string, length int) string {
	if length > len(digests) {
		length = len(digests)
	}
	sum := sha256.Sum256([]byte(strings.Join(digests[:length], "")))
	return hex.EncodeToString(sum[:])
}

type perchHeld struct {
	length      int
	digest      string
	toolsDigest string
}

func perchReadHeld(h http.Header) (perchHeld, bool) {
	length, err := strconv.Atoi(strings.TrimSpace(h.Get(perchHeldLengthHeader)))
	if err != nil || length < 1 {
		return perchHeld{}, false
	}
	digest := strings.TrimSpace(h.Get(perchHeldDigestHeader))
	if len(digest) != 64 || !perchIsHex(digest) {
		return perchHeld{}, false
	}
	return perchHeld{
		length:      length,
		digest:      digest,
		toolsDigest: strings.TrimSpace(h.Get(perchHeldToolsHeader)),
	}, true
}

func perchIsHex(s string) bool {
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

type perchDeltaPlan struct {
	use           bool
	baseLength    int
	baseDigest    string
	toolsDigest   string
	toolsByDigest bool
}

// perchPlanDelta decides whether the next call can be a delta. The confirmed
// base must belong to the same run, be fresh, and be a prefix of the current
// message digests.
func perchPlanDelta(state *perchConvState, runID string, digests []string, toolsDigest string) perchDeltaPlan {
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.runID != runID || state.digest == "" || len(state.messageDigests) == 0 {
		return perchDeltaPlan{}
	}
	if time.Since(state.confirmedAt) > perchDeltaFreshFor {
		return perchDeltaPlan{}
	}
	if len(state.messageDigests) > len(digests) {
		return perchDeltaPlan{}
	}
	for i, d := range state.messageDigests {
		if digests[i] != d {
			return perchDeltaPlan{}
		}
	}
	toolsByDigest := toolsDigest != "" && state.toolsDigest == toolsDigest
	return perchDeltaPlan{
		use:           true,
		baseLength:    len(state.messageDigests),
		baseDigest:    state.digest,
		toolsDigest:   toolsDigest,
		toolsByDigest: toolsByDigest,
	}
}

// perchSettleDelta records the server's held headers after a call. It only
// confirms when the server held exactly the messages just sent and its digest
// matches ours; otherwise the base is dropped and the next call sends a whole
// body again.
func perchSettleDelta(state *perchConvState, runID string, digests []string, toolsDigest string, held perchHeld, ok bool) bool {
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.runID != runID {
		return false
	}
	if ok && held.length == len(digests) && held.toolsDigest == toolsDigest && held.digest == perchPrefixDigest(digests, len(digests)) {
		state.messageDigests = append([]string(nil), digests...)
		state.toolsDigest = toolsDigest
		state.digest = held.digest
		state.confirmedAt = time.Now()
		return true
	}
	state.messageDigests = nil
	state.toolsDigest = ""
	state.digest = ""
	state.confirmedAt = time.Time{}
	return false
}
