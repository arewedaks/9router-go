package providers

import "strings"

// Free-pi wire contract constants.
//
// Everything here is a fact about api.freepi.ai that more than one layer of this
// repository needs: the executor builds requests from it, the OAuth handler runs
// the login flow with it, the dashboard exposes it, and the quota reader parses
// it. Keeping them in one file (rather than re-typing string literals per
// package) is what lets the contract test in freepi_contract_test.go pin them
// against the recorded fixtures in testdata/freepi.
//
// Provenance, per value:
//   - dennisonbertram/free-pi-cli — the official CLI (authoritative for the wire
//     contract it dials: src/provider.ts, src/auth-flow.ts, src/consent.ts,
//     src/update-check.ts, src/commands.ts).
//   - hungkevin/free-pi-cli-proxy — a working third-party proxy against the same
//     upstream (authoritative for operational behaviour the CLI never hits:
//     server.mjs).
const (
	// FreePiProviderID is the registry id; FreePiAlias is the published prefix
	// (free-pi/<model> and fp/<model> both resolve here).
	FreePiProviderID = "free-pi"
	FreePiAlias      = "fp"

	// FreePiBaseURL is the chat endpoint. The executor derives the sibling
	// routes (auth, ads, session) from its origin rather than hardcoding a
	// second copy of the host, so FREEPI_BASE_URL-style overrides stay possible.
	FreePiBaseURL = "https://api.freepi.ai/v1/chat/completions"

	// FreePiOrigin is the API root, used for /v1/chat/completions' siblings:
	// /auth/*, /ads/*, /session/reset, /client-version, /me, /me/stats.
	FreePiOrigin = "https://api.freepi.ai"

	// FreePiConsentVersion is the consent revision the server expects at
	// POST /auth/consent (src/consent.ts CONSENT_VERSION). The dashboard renders
	// the matching text verbatim and requires an explicit accept; the server
	// rejects a poll that arrives without recorded consent (403 consent_required).
	FreePiConsentVersion = "4"

	// FreePiClientVersion is the fallback for the x-client-version header. The
	// server enforces a minimum (GET /client-version → `min`) and refuses older
	// clients outright with HTTP 426 upgrade_required, so this must stay at or
	// above that floor; at login we replace it with the server-reported `latest`.
	//
	// This floor MOVES. It was 0.6.2 when the provider was ported, 0.6.18 the
	// same evening, and 0.6.19 a few hours later — with 0.6.18 answering
	// "below the required minimum (0.6.19)". A stale value bricks every request
	// until it is raised, which is why sign-in overwrites it from the live
	// response and why FreePiClientVersion only has to be a sane floor, not the
	// newest number. Raised to the server's own minimum again (min 0.6.28 as of
	// 2026-12-20) so a failed /client-version lookup still clears the floor.
	FreePiClientVersion = "0.6.28"

	// FreePiDefaultModel is what the server publishes as `default_model`
	// (2026-12-20 capture: "particle"). The previous value "deepseek-v4-flash"
	// was retired upstream, and a fresh connection seeded with it answered
	// model_not_found. The id below is seeded into the static catalog only so a
	// freshly added connection is routable before the catalogue import runs.
	FreePiDefaultModel = "particle"

	// FreePiSessionCap is how many concurrent sessions one account tolerates
	// (hungkevin/free-pi-cli-proxy server.mjs:958, and the 409 message text). We
	// deliberately occupy a single session and treat the rest as unspent
	// headroom: the session id is derived from account identity, so every
	// connection and every process converges on the same one.
	FreePiSessionCap = 4
)

// Free-pi upstream error codes. Branch on the code, never on the message text:
// the wording is server-owned and changes between deploys (the CLI's own
// error-notice extension makes the same point).
const (
	// FreePiCodeConcurrentSession means the account already holds
	// FreePiSessionCap live sessions. It is a count problem, not a contention
	// problem — a human CLI's sessions are indistinguishable from our own. The
	// documented remedy is POST /session/reset ("/close-other-session" in the
	// CLI), applied at most once per request.
	FreePiCodeConcurrentSession = "concurrent_session"

	// FreePiCodeRateLimitExceeded is the HOURLY request cap for this account. It
	// clears at the next hour boundary, so the right response is a short lock
	// and rotation eligibility — not a long backoff.
	FreePiCodeRateLimitExceeded = "rate_limit_exceeded"

	// The remaining 429 codes mean "the day's free allowance is spent". Each is a
	// named constant (not just a string in the slice below) because the error
	// classifier matches on them by name; a typo in a rule would be a typo in a
	// cooldown nobody notices until the retry budget is gone.
	FreePiCodeDailyCreditLimited = "creditlimitexceeded"
	FreePiCodeBillingError       = "billing_error"
	FreePiCodeBudgetLimitError   = "budgetlimiterror"
	FreePiCodeGoUsageLimitError  = "gousagelimiterror"

	// FreePiCodeConsentRequired arrives as HTTP 403 from POST /auth/token when
	// the server has no recorded consent for the login session.
	FreePiCodeConsentRequired = "consent_required"
)

// FreePiDailyQuotaCodes are the 429 codes that mean "the day's free allowance is
// spent". They must never be retried on the same account: the limit does not
// clear until 00:00, so a retry only burns the budget and delays the error
// (hungkevin/free-pi-cli-proxy server.mjs:1057).
var FreePiDailyQuotaCodes = []string{
	FreePiCodeDailyCreditLimited,
	"insufficient_quota",
	FreePiCodeBillingError,
	FreePiCodeBudgetLimitError,
	FreePiCodeGoUsageLimitError,
}

// FreePiIsDailyQuotaCode reports whether a 429 code means the daily allowance is
// gone rather than an hourly throttle.
func FreePiIsDailyQuotaCode(code string) bool {
	for _, c := range FreePiDailyQuotaCodes {
		if c == code {
			return true
		}
	}
	return false
}

// FreePiImpressionHosts are the only hosts we will follow an ad `imp_url` to.
// The URL is upstream-supplied and we fetch it server-side, so an unvalidated
// host is an SSRF primitive; the reference proxy applies the same check
// (server.mjs:350).
var FreePiImpressionHosts = []string{"trygravity.ai", "trygravity.com"}

// FreePiAdGateMessage is how upstream refuses to serve a completion until its
// ad requirement is met.
//
// It is NOT an HTTP error. Measured live (2026-11-11): the request answers HTTP
// 200 with finish_reason "stop" and usage all zeroes, and the gate text arrives
// as the assistant message. Two consequences follow, and both are why this is
// matched as a marker rather than classified as a failure:
//
//   - a client that only checks the status code renders the instruction as if
//     the model had said it (which is exactly what happened through the pi
//     harness in front of this gateway);
//   - because usage is zero, the request costs the account nothing, so the gate
//     must never be mistaken for a real turn when counting spend.
//
// The 403 variant this constant used to hold ("Ads aren't showing for this
// account") never appeared in any observed response and is retained only so an
// older account state is still recognised.
var FreePiAdGateMessages = []string{
	"free-pi is free because it shows ads",
	"ads aren't showing for this account",
	"ads_required",
}

// FreePiIsAdGate reports whether a response body is the ad gate rather than a
// completion. Matching is case-insensitive and deliberately phrase-based: the
// tail of the message (the `npx free-pi-cli@latest` advice) changes with the
// client version, so only the stable opening clause is matched.
func FreePiIsAdGate(text string) bool {
	if text == "" {
		return false
	}
	lower := strings.ToLower(text)
	for _, m := range FreePiAdGateMessages {
		if strings.Contains(lower, strings.ToLower(m)) {
			return true
		}
	}
	return false
}

// FreePiOwnershipRefusalMessages are how upstream refuses a conversation that
// was opened by a different session id. free-pi binds a conversation to the
// x-session-id that created it, so replaying it under another account's
// session is refused regardless of how healthy both credentials are.
//
// The refusal is a property of the CONVERSATION, not of the account: the same
// account serves any other conversation fine. Callers must therefore never
// park the connection on it (no cooldown, no backoff), only move on.
var FreePiOwnershipRefusalMessages = []string{
	"belongs to another user/session",
	"belongs to another account",
	"account rotation is not allowed",
	"conversation belongs to another",
}

// FreePiIsConversationOwnershipRefusal reports whether a body or error text is
// that refusal. Phrase-based like FreePiIsAdGate, because the surrounding
// wording is server-owned and changes between deploys.
func FreePiIsConversationOwnershipRefusal(text string) bool {
	if text == "" {
		return false
	}
	lower := strings.ToLower(text)
	for _, m := range FreePiOwnershipRefusalMessages {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}
