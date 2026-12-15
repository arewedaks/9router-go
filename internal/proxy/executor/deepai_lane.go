package executor

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	json "encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"9router/proxy/internal/log"
	"9router/proxy/internal/providers"
	"9router/proxy/internal/proxy"
)

// DeepAI lane 10 — the attested lane DeepAI Code 0.3.60 speaks.
//
// Lane 4 (what this lane used before) only needed X-DeepAI-Code-Theos and
// X-DeepAI-Code-Machine. Lane 8 makes the client prove itself: the app answers a
// check-in on /theos with X-DeepAI-Code-Proof, and tags every model call with a
// second proof over that call's body. Both proofs are signatures made by the
// vendor's native helper (t3-resource-monitor --attest), which holds the build
// key — so this package never mints them, it asks an operator-supplied helper.
//
// Taken from the vendor client bundle (apps/server/dist/binCli-*.mjs, 0.3.55):
//
//	DEEPAI_LANE_HEADERS   = {X-DeepAI-Code-Theos:"9", X-DeepAI-Code-Instance:<16-byte hex, per process>}
//	DEEPAI_CHECK_IN_HEADER= "X-DeepAI-Code-Check-In"   nonce from the last /theos
//	DEEPAI_BEACON_HEADER  = "X-DeepAI-Code-Beacon"     "v=<ver>;up=<uptime>;pi=<0|1>;focus=<0|1>"
//	DEEPAI_PROOF_HEADER   = "X-DeepAI-Code-Proof"
//	check-in proof request= {n: nonce, a: sha256hex(apiKey), m: machine, i: instance, v: version}
//	call proof request    = {n: nonce, b: sha256hex(body)}
//	/theos answer         = {check_in: {nonce: 32 hex, seconds: N}, ...}, refreshed at half-life
//	/theos  carries       lane + machine + Check-In + Beacon + Proof
//	/model call carries   lane + machine + Proof
//
// The helper is deliberately NOT in this repository: it carries the vendor's
// signing key and this repository is public. Point DEEPAI_ATTEST_HELPER at it.
// Unset (or failing), the Proof header is omitted — the same state the vendor's
// own client is in while its helper is down, and the vendor's rule is that no
// request waits long or fails for its proof.
const (
	DeepAIInstanceHeader = "X-DeepAI-Code-Instance"
	DeepAICheckInHeader  = "X-DeepAI-Code-Check-In"
	DeepAIBeaconHeader   = "X-DeepAI-Code-Beacon"
	DeepAIProofHeader    = "X-DeepAI-Code-Proof"

	// DeepAIAttestHelperEnv names the operator-supplied attestation helper. It
	// is invoked as `<helper> --attest` with one JSON request per line on stdin
	// and one hex proof per line on stdout.
	DeepAIAttestHelperEnv = "DEEPAI_ATTEST_HELPER"

	// DeepAIClientVersion is the client version the lane headers advertise.
	DeepAIClientVersion = "0.3.55"
)

// deepAIInstanceID is one 16-byte hex value per process, exactly as the app
// generates it at startup. The server ties a check-in to the instance that made
// it, so it must be stable for the process lifetime, not per request.
var deepAIInstanceID = newDeepAIInstanceID()

// DeepAIInstanceID exposes the per-process instance id so the quota path sends
// the same value the model path does.
func DeepAIInstanceID() string { return deepAIInstanceID }

func newDeepAIInstanceID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// Opaque to the server, so a timestamp is a fine stand-in when the host
		// has no entropy source.
		return hex.EncodeToString([]byte(fmt.Sprintf("%016d", time.Now().UnixNano())))
	}
	return hex.EncodeToString(b)
}

var deepAIProcessStart = time.Now()

// deepAIBeacon builds the telemetry header. Facts this process cannot know
// (whether a Pi relay just happened, whether a window is focused) are left out,
// which is the vendor's own rule for its beacon.
func deepAIBeacon() string {
	return fmt.Sprintf("v=%s;up=%d", DeepAIClientVersion, int(time.Since(deepAIProcessStart).Seconds()))
}

// deepAIProofShape is the vendor's own test for a helper answer.
var deepAIProofShape = regexp.MustCompile(`^[0-9a-f]{24,64}$`)

// deepAIProofValue asks the operator's attestation helper to sign one request.
// False means "no proof available" — no helper configured, helper failed, or an
// answer that is not a proof. Every caller treats that as "send no Proof header"
// rather than failing the request.
func deepAIProofValue(request map[string]any) (string, bool) {
	helper := strings.TrimSpace(os.Getenv(DeepAIAttestHelperEnv))
	if helper == "" {
		return "", false
	}
	line, err := json.Marshal(request)
	if err != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, helper, "--attest")
	cmd.Stdin = bytes.NewReader(append(line, '\n'))
	// ponytail: one helper process per proof. The vendor keeps a child alive and
	// writes lines to it; spawning is simpler and costs a few ms. Move to a
	// persistent child if proof latency ever shows up in a profile.
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	answer := strings.TrimSpace(string(out))
	if !deepAIProofShape.MatchString(answer) {
		return "", false
	}
	return answer, true
}

func deepAIAccountDigest(apiKey string) string {
	sum := sha256.Sum256([]byte(apiKey))
	return hex.EncodeToString(sum[:])
}

func deepAIBodyDigest(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// ---- check-in state ----

type deepAICheckInState struct {
	nonce   string
	expires time.Time
}

var (
	deepAICheckInMu sync.Mutex
	deepAICheckIns  = map[string]deepAICheckInState{}
)

// deepAICheckIn returns the cached nonce for a connection while it is still
// valid, and "" when the caller has to renew it.
func deepAICheckIn(connectionID string) string {
	deepAICheckInMu.Lock()
	defer deepAICheckInMu.Unlock()
	st, ok := deepAICheckIns[connectionID]
	if !ok || st.nonce == "" || time.Now().After(st.expires) {
		return ""
	}
	return st.nonce
}

// deepAIStoreCheckIn caches a nonce until half its lifetime has passed, the
// vendor's own renewal cadence.
func deepAIStoreCheckIn(connectionID, nonce string, seconds int) {
	if connectionID == "" || nonce == "" || seconds <= 0 {
		return
	}
	deepAICheckInMu.Lock()
	deepAICheckIns[connectionID] = deepAICheckInState{
		nonce:   nonce,
		expires: time.Now().Add(time.Duration(seconds) * time.Second / 2),
	}
	deepAICheckInMu.Unlock()
}

// ResetDeepAICheckIns drops every cached check-in. Used by tests; the state is
// per-connection and self-expiring, so nothing else needs to clear it.
func ResetDeepAICheckIns() {
	deepAICheckInMu.Lock()
	deepAICheckIns = map[string]deepAICheckInState{}
	deepAICheckInMu.Unlock()
}

// ---- /theos ----

// deepAITheosRequest returns the URL and headers for the check-in, keeping an
// edge relay in the path: the relay forwards to x-relay-target + x-relay-path,
// so the check-in has to travel the same way the model call does.
func deepAITheosRequest(cfg *providers.ProviderConfig) (string, map[string]string, bool) {
	if cfg == nil {
		return "", nil, false
	}
	headers := make(map[string]string, len(cfg.StaticHeaders)+1)
	for k, v := range cfg.StaticHeaders {
		headers[k] = v
	}
	if headers["x-relay-target"] != "" {
		headers["x-relay-path"] = "/deepai_code/theos"
		return cfg.BaseURL, headers, cfg.BaseURL != ""
	}
	if cfg.BaseURL == "" {
		return "", nil, false
	}
	return strings.TrimSuffix(cfg.BaseURL, "/chat/completions") + "/theos", headers, true
}

// deepAIEnsureCheckIn returns the nonce a model call should present, renewing it
// through /theos when the cached one has aged out. It never fails the request: a
// check-in that does not answer leaves the caller with no nonce, which is the
// same state the vendor's client is in while its own helper is unavailable.
func deepAIEnsureCheckIn(ctx context.Context, req *Request) string {
	if req == nil || req.Config == nil || req.APIKey == "" || req.ConnectionID == "" {
		return ""
	}
	if nonce := deepAICheckIn(req.ConnectionID); nonce != "" {
		return nonce
	}
	url, headers, ok := deepAITheosRequest(req.Config)
	if !ok {
		return ""
	}
	headers["Content-Type"] = "application/json"
	headers["Accept"] = "application/json"
	headers["Api-Key"] = req.APIKey
	headers[DeepAIInstanceHeader] = deepAIInstanceID
	headers[DeepAIBeaconHeader] = deepAIBeacon()
	if proof, ok := deepAIProofValue(map[string]any{
		"n": "",
		"a": deepAIAccountDigest(req.APIKey),
		"m": headers["X-DeepAI-Code-Machine"],
		"i": deepAIInstanceID,
		"v": DeepAIClientVersion,
	}); ok {
		headers[DeepAIProofHeader] = proof
	}

	client := req.Client
	if client == nil {
		client = http.DefaultClient
	}
	callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	r, err := proxy.DoRequest(callCtx, client, http.MethodGet, url, headers, nil)
	if err != nil {
		log.Warn("deepai", "check-in failed", "error", err)
		return ""
	}
	defer r.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	nonce, seconds := parseDeepAICheckIn(raw)
	if nonce == "" {
		return ""
	}
	deepAIStoreCheckIn(req.ConnectionID, nonce, seconds)
	return nonce
}

// parseDeepAICheckIn reads check_in{nonce,seconds} out of a /theos answer. The
// nonce is validated with the vendor's own rule (32 lowercase hex) so a body
// that is not a check-in can never be echoed back as one.
func parseDeepAICheckIn(raw []byte) (string, int) {
	var payload struct {
		CheckIn struct {
			Nonce   string `json:"nonce"`
			Seconds int    `json:"seconds"`
		} `json:"check_in"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", 0
	}
	nonce := payload.CheckIn.Nonce
	if len(nonce) != 32 || !isLowerHex(nonce) || payload.CheckIn.Seconds <= 0 {
		return "", 0
	}
	return nonce, payload.CheckIn.Seconds
}

func isLowerHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// applyDeepAIProof adds the lane-8 proof to a model call. The check-in header is
// deliberately absent here: only /theos carries Check-In and Beacon.
func applyDeepAIProof(ctx context.Context, req *Request) {
	if req == nil || req.Config == nil {
		return
	}
	if req.Config.StaticHeaders == nil {
		req.Config.StaticHeaders = map[string]string{}
	}
	nonce := deepAIEnsureCheckIn(ctx, req)
	if nonce == "" {
		return
	}
	if proof, ok := deepAIProofValue(map[string]any{
		"n": nonce,
		"b": deepAIBodyDigest(req.Body),
	}); ok {
		req.Config.StaticHeaders[DeepAIProofHeader] = proof
	}
}
