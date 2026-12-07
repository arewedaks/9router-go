package providers

import (
	"net/http"
	"net/url"
	"strings"
)

// ProviderConfig describes how to reach an upstream provider.
type ProviderConfig struct {
	BaseURL       string
	AuthHeader    string            // "Authorization" or "x-api-key"
	AuthScheme    string            // "bearer" or "raw"
	NoAuth        bool              // true = no API key required
	DefaultAPIKey string            // fallback API key when none provided
	StaticHeaders map[string]string // extra headers to set on every request
	Format        string            // "" (OpenAI standard), "gemini-native"
	ImageURL      string            // override /images/generations endpoint
	TTSURL        string            // override /audio/speech endpoint
	STTURL        string            // override /audio/transcriptions endpoint
	VideoURL      string            // override /videos/generations endpoint
	VoicesURL     string            // override /audio/voices listing endpoint
	FetchURL      string            // override /web/fetch endpoint (Jina, Firecrawl, etc.)
	FetchMethod   string            // HTTP method for fetch: GET or POST (default POST)
	// UsageURL is the provider's quota/credit endpoint, when it differs from the
	// chat gateway. Mirrors upstream's `transport.usage.url`: CodeBuddy bills
	// from /v2/billing/meter/get-user-resource, not from the chat route, so the
	// quota tracker cannot derive it. Empty means "no quota API" and the tracker
	// reports that instead of guessing a path.
	UsageURL string

	// SubscriptionURL answers which plan a connection is on. Only providers
	// whose quota shape depends on the tier need it: Antigravity's free accounts
	// expose no 5h window, so reading their per-model numbers as one reports a
	// limit that does not exist. Empty means "tier is unknown, assume the
	// conservative reading".
	SubscriptionURL string

	// ModelFormats maps a model id to the transport one gateway serves it on,
	// when a single key spans several endpoints and the gateway rejects the
	// wrong one (Alysis: chat for DeepSeek/GLM, /responses for GPT, /messages
	// for Claude). Empty for every provider that speaks one protocol.
	ModelFormats map[string]string
}

// FormatClaude marks a provider whose upstream speaks the Anthropic Messages
// API (POST /v1/messages) rather than the OpenAI chat-completions shape.
//
// This is the general "the upstream is Claude-format" signal, distinct from
// isAnthropicUpstream (which identifies Anthropic's own host and gates
// Claude-specific auth behaviour). A third-party gateway that fronts Claude
// models — AgentRouter, ZCode — uses this so the request body is converted to
// Messages format and the response converted back.
const FormatClaude = "claude"

// IsClaudeFormat reports whether the provider's upstream speaks the Anthropic
// Messages API.
func (p *ProviderConfig) IsClaudeFormat() bool { return p.Format == FormatClaude }

// FormatOpenAIResponses marks an upstream reached over the Responses API
// (POST /responses) instead of chat completions.
const FormatOpenAIResponses = "openai-responses"

// ForModel returns the config the given model must be sent with. Providers with
// no ModelFormats entry get themselves back untouched; a gateway that serves
// one key on several endpoints gets a copy whose Format and BaseURL point at the
// model's own transport.
//
// The BaseURL is rewritten from its /chat/completions suffix, which is how the
// registry and connection rows store a chat gateway's endpoint, so a provider
// only has to declare the mapping rather than three full URLs.
func (p *ProviderConfig) ForModel(model string) *ProviderConfig {
	format, ok := p.ModelFormats[model]
	if !ok || format == "" || format == p.Format {
		return p
	}
	cloned := *p
	cloned.Format = format
	base := strings.TrimSuffix(p.BaseURL, "/chat/completions")
	switch format {
	case FormatClaude:
		cloned.BaseURL = base + "/messages"
		headers := make(map[string]string, len(p.StaticHeaders)+1)
		for k, v := range p.StaticHeaders {
			headers[k] = v
		}
		if _, ok := headers["anthropic-version"]; !ok {
			headers["anthropic-version"] = "2023-06-01"
		}
		cloned.StaticHeaders = headers
	case FormatOpenAIResponses:
		cloned.BaseURL = base + "/responses"
	}
	return &cloned
}

// IsGeminiNative returns true if provider uses Gemini-native format.
func (p *ProviderConfig) IsGeminiNative() bool { return p.Format == "gemini-native" }

// IsGeminiOpenAICompat returns true if provider is Gemini behind an
// OpenAI-compatible endpoint whose tool schema validation is as strict as the
// native one (e.g. the "gemini" provider at /v1beta/openai/chat/completions).
func (p *ProviderConfig) IsGeminiOpenAICompat() bool { return p.Format == "gemini-openai" }

// KnownProviders maps provider IDs to their upstream configuration.
var KnownProviders = map[string]ProviderConfig{
	"openai": {
		BaseURL:    "https://api.openai.com/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		ImageURL:   "https://api.openai.com/v1/images/generations",
	},
	"anthropic": {
		BaseURL:    "https://api.anthropic.com/v1/messages",
		AuthHeader: "x-api-key",
		AuthScheme: "raw",
	},
	// AgentRouter fronts Claude models behind the Anthropic Messages API, so the
	// request body must be converted to Messages format. It accepts any model id
	// (passthrough), and needs the Claude CLI identity headers to authenticate.
	"agentrouter": {
		BaseURL:    "https://agentrouter.org/v1/messages",
		AuthHeader: "x-api-key",
		AuthScheme: "raw",
		Format:     FormatClaude,
		StaticHeaders: map[string]string{
			"anthropic-version": "2023-06-01",
			"User-Agent":        "claude-cli/2.1.258 (external, sdk-cli)",
			"X-App":             "cli",
		},
	},
	// zcode: ZCode start-plan lane. Auth is the plan JWT stored on each
	// connection (device-flow login), never a shared key. Format=claude: the plan
	// endpoint speaks Anthropic Messages, so the dispatcher converts OpenAI
	// bodies and flags the reply lane.
	"zcode": {
		BaseURL: "https://zcode.z.ai/api/v1/zcode-plan/anthropic/v1/messages",
		Format:  FormatClaude,
	},
	"deepseek": {
		BaseURL:    "https://api.deepseek.com/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"nace": {
		BaseURL:    "https://console.nace.ai/v1/decisions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	// DeepAI Code: the desktop IDE's managed LLM lane. The auth header is
	// `Api-Key` (not Authorization), and the lane is versioned by
	// `X-DeepAI-Code-Theos` — the server refuses a metered call with
	// `machine_required` when that lane header is missing, and buckets the
	// per-machine daily allowance by `X-DeepAI-Code-Machine`. Lane 8 (client
	// 0.3.55) additionally requires the attestation headers the executor adds
	// in deepai_lane.go. Verified live: POST
	// https://api.deepai.org/deepai_code/chat/completions with no key
	// answers {"error":{"type":"auth_required"}}. Default model glm-5.3-flash.
	"deepai": {
		BaseURL:    "https://api.deepai.org/deepai_code/chat/completions",
		AuthHeader: "Api-Key",
		AuthScheme: "raw",
		StaticHeaders: map[string]string{
			"X-DeepAI-Code-Theos": "8",
		},
		UsageURL: "https://api.deepai.org/deepai_code/theos",
		// gpt-6-astra is the one lane model the catalog marks
		// api=openai-responses: /chat/completions answers 400
		// "not available on this endpoint" for it, while the other 17 ids
		// serve fine on chat. ForModel routes just that id to /responses via
		// the codex executor.
		ModelFormats: map[string]string{
			"gpt-6-astra": FormatOpenAIResponses,
		},
	},
	"deepinfra": {
		BaseURL:    "https://api.deepinfra.com/v1/openai/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"zenmux": {
		BaseURL:    "https://zenmux.ai/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		ImageURL:   "https://zenmux.ai/v1/images/generations",
	},
	"groq": {
		BaseURL:    "https://api.groq.com/openai/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	// Clixad: a coding-agent gateway (npm clixad, GitHub clixad/cli) whose
	// metering gateway at clixad.onrender.com serves OpenAI-shape chat behind
	// a Bearer token minted by GitHub device flow (stored by the CLI in
	// ~/.clixad/config.json alongside the origin it was minted on —
	// tokenGateway — which the gateway binds the token to, so the origin is
	// part of the credential, not an install detail). The token answers
	// /v1/chat/completions with a Bearer header; GET /v1/models is public and
	// lists the free/budget/premium tiers and retired-models mapping. The
	// quota handler reads GET /v1/wallet (balance + daily free grant):
	// credits are ad-fundable and the balance only shows up in the
	// data.clixad block of a chat response too, but /v1/wallet is the
	// dedicated endpoint the CLI polls. Probe model gpt-5-nano is the
	// cheapest free id every entitled key can call.
	"clixad": {
		BaseURL:    "https://clixad.onrender.com/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		UsageURL:   "https://clixad.onrender.com/v1/wallet",
	},
	"nvidia": {
		BaseURL:    "https://integrate.api.nvidia.com/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"openrouter": {
		BaseURL:    "https://openrouter.ai/api/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		// Chat base carries /chat/completions, so image requests need their own
		// URL; without it the multimodal fallback builds
		// ".../chat/completions/images/generations" and OpenRouter answers 404.
		ImageURL: "https://openrouter.ai/api/v1/images/generations",
		StaticHeaders: map[string]string{
			"HTTP-Referer": "https://endpoint-proxy.local",
			"X-Title":      "Endpoint Proxy",
		},
	},
	"cerebras": {
		BaseURL:    "https://api.cerebras.ai/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"together": {
		BaseURL:    "https://api.together.xyz/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"fireworks": {
		BaseURL:    "https://api.fireworks.ai/inference/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"opencode": {
		// v2 moved free-tier inference from /zen/v1/* to /inference/v1/*.
		// The old path now answers 403 FreeTierError ("OpenCode's free tier can
		// only be used from within OpenCode") for every request, tools or not —
		// it is a hard 404-style redirect, not a policy gate. Only the new path
		// still serves the free tier.
		BaseURL:       "https://opencode.ai/inference/v1/chat/completions",
		AuthHeader:    "Authorization",
		AuthScheme:    "bearer",
		DefaultAPIKey: "public",
		StaticHeaders: map[string]string{"x-opencode-client": "desktop"},
		// The free tier takes the literal key "public" and needs no account.
		// Without this flag the provider never reaches the no-auth branch in
		// getConnectionForProvider, so its configured proxy pool was silently
		// ignored and every request went out over the host's own IP — exactly
		// what an operator routes through a pool to avoid.
		NoAuth: true,
	},
	"gemini": {
		BaseURL:    "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		Format:     "gemini-openai",
		// Advertises Gemini's image models on /v1/models/image; generation goes
		// through the same chat path. Without it the endpoint omits the provider
		// even though its catalogue (registry_models.go:gemini) lists them.
		ImageURL: "https://generativelanguage.googleapis.com/v1beta/models",
	},
	"antigravity": {
		BaseURL:    "https://daily-cloudcode-pa.googleapis.com",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		Format:     "gemini-native",
		// Image requests never touch BaseURL: the media handler routes image
		// models through the Gemini executor envelope. The URL is carried only
		// so /v1/models/image advertises the provider's image models at all.
		ImageURL: "https://daily-cloudcode-pa.googleapis.com/v1internal:generateContent",
		// The quota RPCs live on cloudcode-pa, not on the chat host above.
		// fetchAvailableModels answers per-model remaining fractions and
		// retrieveUserQuotaSummary the weekly/5h buckets.
		UsageURL:        "https://cloudcode-pa.googleapis.com/v1internal:retrieveUserQuotaSummary",
		SubscriptionURL: "https://cloudcode-pa.googleapis.com/v1internal:loadCodeAssist",
	},
	"github": {
		BaseURL:    "https://api.githubcopilot.com/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		// The CLI identity (copilot-developer-cli) unlocks the full entitled
		// model catalogue; the older vscode-chat identity returned a narrower
		// list. See github_copilot_profile.go.
		StaticHeaders: GitHubCopilotChatHeaders("application/json", "user"),
		// The GPT-5.6/6.x and codex families are Responses-API only: /models
		// advertises supported_endpoints ["/responses","ws:/responses"] for
		// them, and chat/completions answers 400
		// {"code":"model_not_supported"} (measured 2026-10-27).
		ModelFormats: map[string]string{
			"gpt-5.3-codex":        FormatOpenAIResponses,
			"gpt-5.4-nano":         FormatOpenAIResponses,
			"gpt-5.6-luna":         FormatOpenAIResponses,
			"gpt-5.6-sol":          FormatOpenAIResponses,
			"gpt-5.6-terra":        FormatOpenAIResponses,
			"gpt-5.6-luna-utility": FormatOpenAIResponses,
			"gpt-6.1-sol":          FormatOpenAIResponses,
			"gpt-6-astra":          FormatOpenAIResponses,
			"gpt-6-luna":           FormatOpenAIResponses,
			"gpt-6-sol":            FormatOpenAIResponses,
			"mai-code-1.1-flash":   FormatOpenAIResponses,
		},
	},
	"mistral": {
		BaseURL:    "https://api.mistral.ai/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	// ADCode's included AI (Tagflow). OpenAI-shaped on the vendor's own gateway,
	// but the bearer is a short-lived Firebase ID token: the connection stores the
	// refresh token and the executor mints the ID token per request (see
	// executor/adcode.go). The URL and headers are pinned in adcode.go.
	"adcode": {
		BaseURL:    AdCodeTagflowBase + "/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		StaticHeaders: map[string]string{
			"User-Agent":          AdCodeUserAgent,
			"x-adcode-ai-source":  "chat",
			"x-adcode-ai-persona": "coding-assistant",
			"x-adcode-platform":   "linux",
		},
		UsageURL: AdCodeUsageURL,
	},
	// OmniRush serves only the Responses API (streaming); chat completions answer
	// 404 unsupported_model_endpoint. FormatOpenAIResponses routes it through the
	// codex executor, which builds exactly the body the gateway demands
	// (input list, store:false, stream:true). The identity headers are not
	// optional: a versioned User-Agent is refused as a lookalike.
	"omnirush": {
		BaseURL:    OmniRushOrigin + "/v1/responses",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		Format:     FormatOpenAIResponses,
		StaticHeaders: map[string]string{
			"User-Agent":        OmniRushUserAgent,
			"X-OmniRush-Client": "cli/" + OmniRushDefaultClientVersion,
		},
	},
	// Wally is RunAnywhere's inference gateway. It speaks the OpenAI chat shape
	// on /v1, so it needs the same transport as any other compatible endpoint;
	// only the host and the key differ.
	"wally": {
		BaseURL:    "https://inference.runanywhere.ai/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		// /v1/me is the only usage surface RunAnywhere exposes; the OpenAI-shaped
		// /v1/credits and /v1/usage paths are 401/404 for an API key.
		UsageURL: "https://inference.runanywhere.ai/v1/me",
	},
	"perplexity": {
		BaseURL:    "https://api.perplexity.ai/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"xai": {
		BaseURL:    "https://api.x.ai/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		ImageURL:   "https://api.x.ai/v1/images/generations",
		VideoURL:   "https://api.x.ai/v1/videos",
	},
	"cohere": {
		BaseURL:    "https://api.cohere.ai/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"ollama": {
		BaseURL:     "http://localhost:11434/v1/chat/completions",
		AuthHeader:  "Authorization",
		AuthScheme:  "bearer",
		FetchURL:    "https://ollama.com/api/web_fetch",
		FetchMethod: "POST",
	},
	"siliconflow": {
		BaseURL:    "https://api.siliconflow.com/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"cloudflare-ai": {
		// Workers AI needs the account id in the path, so the real URL is built
		// per connection by providers.AccountScopedBaseURL; this placeholder only
		// keeps auth metadata in one place. It must not look usable, or a missing
		// account id would silently send requests to a bogus host.
		BaseURL:    "",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"mimo-free": {
		BaseURL:       "https://api.xiaomimimo.com/api/free-ai/openai/chat",
		AuthHeader:    "Authorization",
		AuthScheme:    "bearer",
		DefaultAPIKey: "mimo-dynamic",
		NoAuth:        true,
	},
	"blackbox": {
		BaseURL:    "https://api.blackbox.ai/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"featherless": {
		BaseURL:    "https://api.featherless.ai/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"hyperbolic": {
		BaseURL:    "https://api.hyperbolic.xyz/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"kilocode": {
		BaseURL:    "https://api.kilo.ai/api/openrouter/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"nanobanana": {
		BaseURL:    "https://api.nanobananaapi.ai/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"opencode-go": {
		BaseURL:    "https://opencode.ai/zen/go/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"venice": {
		BaseURL:    "https://api.venice.ai/api/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"vercel-ai-gateway": {
		BaseURL:    "https://ai-gateway.vercel.sh/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		ImageURL:   "https://ai-gateway.vercel.sh/v1/images/generations",
	},
	"volcengine-ark": {
		BaseURL:    "https://ark.cn-beijing.volces.com/api/coding/v3/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"xiaomi-mimo": {
		BaseURL:    "https://api.xiaomimimo.com/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"xiaomi-tokenplan": {
		BaseURL:    "https://token-plan-sgp.xiaomimimo.com/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"chutes": {
		BaseURL:    "https://llm.chutes.ai/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"cline": {
		BaseURL:    "https://api.cline.bot/api/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		StaticHeaders: map[string]string{
			"HTTP-Referer":       "https://cline.bot",
			"X-Title":            "Cline",
			"User-Agent":         "Cline/3.0.61",
			"X-PLATFORM":         "cli",
			"X-PLATFORM-VERSION": "3.0.61",
			"X-CLIENT-TYPE":      "cline-cli",
			"X-CLIENT-VERSION":   "3.0.61",
			"X-CORE-VERSION":     "3.0.61",
			"X-IS-MULTIROOT":     "false",
		},
	},
	"alicode": {
		BaseURL:    "https://coding.dashscope.aliyuncs.com/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"alicode-intl": {
		BaseURL:    "https://dashscope-intl.aliyuncs.com/compatible-mode/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"byteplus": {
		BaseURL:    "https://ark.ap-southeast.bytepluses.com/api/coding/v3/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"codebuddy-cn": {
		BaseURL:    "https://copilot.tencent.com/v2/chat/completions",
		UsageURL:   "https://copilot.tencent.com/v2/billing/meter/get-user-resource",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		StaticHeaders: map[string]string{
			"User-Agent":          "CLI/2.108.1 CodeBuddy/2.108.1",
			"X-Product":           "SaaS",
			"X-IDE-Type":          "CLI",
			"X-IDE-Name":          "CLI",
			"x-requested-with":    "XMLHttpRequest",
			"x-codebuddy-request": "1",
		},
	},
	"codebuddy-intl": {
		BaseURL:    "https://www.codebuddy.ai/v2/chat/completions",
		UsageURL:   "https://www.codebuddy.ai/v2/billing/meter/get-user-resource",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		StaticHeaders: map[string]string{
			"User-Agent":          "IDE/2.108.1 CodeBuddy/2.108.1",
			"X-Product":           "SaaS",
			"X-IDE-Type":          "IDE",
			"X-IDE-Name":          "IDE",
			"x-requested-with":    "XMLHttpRequest",
			"x-codebuddy-request": "1",
		},
	},
	"workbuddy": {
		BaseURL:    "https://www.workbuddy.ai/v2/chat/completions",
		UsageURL:   "https://www.workbuddy.ai/v2/billing/meter/get-user-resource",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		StaticHeaders: map[string]string{
			"User-Agent":          "CLI/2.108.1 WorkBuddy/2.108.1",
			"X-Product":           "SaaS",
			"X-IDE-Type":          "CLI",
			"X-IDE-Name":          "CLI",
			"x-requested-with":    "XMLHttpRequest",
			"x-codebuddy-request": "1",
		},
	},
	"gitlab": {
		BaseURL:    "https://gitlab.com/api/v4/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"glm-cn": {
		BaseURL:    "https://open.bigmodel.cn/api/coding/paas/v4/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"glm": {
		BaseURL:    "https://api.z.ai/api/coding/paas/v4/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"kimchi": {
		BaseURL:    "https://llm.kimchi.dev/openai/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		StaticHeaders: map[string]string{
			"User-Agent": "kimchi/0.1.50",
		},
	},
	"iflow": {
		BaseURL:    "https://apis.iflow.cn/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"alitp-intl": {
		BaseURL:    "https://token-plan.ap-southeast-1.aliyuncs.com/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"fish-audio": {
		BaseURL:    "https://api.fish.audio/v1/tts",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	// free-pi (Free Pi). The bearer is a ~90-day GitHub-device-flow JWT minted at
	// sign-in; the executor additionally sends the per-account headers the CLI
	// always sends (x-session-id, x-client-version), which is why this is not on
	// the default passthrough — see executor/free_pi.go.
	"free-pi": {
		BaseURL:    "https://api.freepi.ai/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},

	"nebius": {
		BaseURL:    "https://api.studio.nebius.ai/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"minimax": {
		BaseURL:    "https://api.minimax.io/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		ImageURL:   "https://api.minimax.io/v1/images/generations",
	},
	"kimi": {
		BaseURL:    "https://api.kimi.com/coding/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"clinepass": {
		BaseURL:    "https://api.cline.bot/api/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		StaticHeaders: map[string]string{
			"HTTP-Referer":       "https://cline.bot",
			"X-Title":            "Cline",
			"User-Agent":         "Cline/3.0.61",
			"X-PLATFORM":         "cli",
			"X-PLATFORM-VERSION": "3.0.61",
			"X-CLIENT-TYPE":      "cline-cli",
			"X-CLIENT-VERSION":   "3.0.61",
			"X-CORE-VERSION":     "3.0.61",
			"X-IS-MULTIROOT":     "false",
		},
	},
	"perplexity-agent": {
		BaseURL:    "https://api.perplexity.ai/v1/responses",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		Format:     "openai-responses",
	},
	"commandcode": {
		BaseURL:    "https://api.commandcode.ai/alpha/generate",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		StaticHeaders: map[string]string{
			// Static identity headers of command-code@1.88.0, upstream parity.
			"User-Agent":             "cli",
			"x-command-code-version": "1.88.0",
			"x-cli-environment":      "production",
			"x-cli-surface":          "cli",
			"x-taste-learning":       "false",
		},
	},
	"ollama-local": {
		BaseURL:    "http://localhost:11434/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"minimax-cn": {
		BaseURL:    "https://api.minimaxi.com/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"kimi-coding": {
		BaseURL:    "https://api.kimi.com/coding/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"claude": {
		BaseURL:    "https://api.anthropic.com/v1/messages",
		AuthHeader: "x-api-key",
		AuthScheme: "raw",
		Format:     FormatClaude,
		StaticHeaders: map[string]string{
			"anthropic-version":                         "2023-06-01",
			"Anthropic-Beta":                            "claude-code-20250219,oauth-2025-04-20,interleaved-thinking-2025-05-14,context-management-2025-06-27,prompt-caching-scope-2026-01-05,advanced-tool-use-2025-11-20,effort-2025-11-24,structured-outputs-2025-12-15,fast-mode-2026-02-01,redact-thinking-2026-02-12,token-efficient-tools-2026-03-28",
			"Anthropic-Dangerous-Direct-Browser-Access": "true",
			"User-Agent":                                "claude-cli/2.1.258 (external, sdk-cli)",
			"X-App":                                     "cli",
			"X-Stainless-Helper-Method":                 "stream",
			"X-Stainless-Retry-Count":                   "0",
		},
	},
	"codex": {
		BaseURL:    "https://chatgpt.com/backend-api/codex/responses",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		// Same reason as antigravity/gemini: the gpt-*-image models are reached
		// through the chat envelope, and this URL only makes them discoverable.
		ImageURL: "https://chatgpt.com/backend-api/codex/responses",
		StaticHeaders: map[string]string{
			"originator": "codex_cli_rs",
			"User-Agent": "codex_cli_rs/0.154.0",
		},
	},
	"grok-cli": {
		BaseURL:    "https://cli-chat-proxy.grok.com/v1/responses",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"kiro": {
		BaseURL:    "https://q.us-east-1.amazonaws.com/generateAssistantResponse",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"elevenlabs": {
		BaseURL:    "https://api.elevenlabs.io",
		AuthHeader: "xi-api-key",
		AuthScheme: "raw",
		TTSURL:     "https://api.elevenlabs.io/v1/text-to-speech",
		VoicesURL:  "https://api.elevenlabs.io/v1/voices",
	},
	"deepgram": {
		BaseURL:    "https://api.deepgram.com",
		AuthHeader: "token",
		AuthScheme: "raw",
		STTURL:     "https://api.deepgram.com/v1/listen",
	},
	"assemblyai": {
		BaseURL:    "https://api.assemblyai.com",
		AuthHeader: "Authorization",
		AuthScheme: "raw",
		STTURL:     "https://api.assemblyai.com/v2/transcript",
	},
	"stability-ai": {
		BaseURL:    "https://api.stability.ai",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		ImageURL:   "https://api.stability.ai/v2beta/stable-image/generate",
	},
	"black-forest-labs": {
		BaseURL:    "https://api.bfl.ai",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		ImageURL:   "https://api.bfl.ai/v1",
	},
	"fal-ai": {
		BaseURL:    "https://queue.fal.run",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		ImageURL:   "https://queue.fal.run",
	},
	"recraft": {
		BaseURL:       "https://external.api.recraft.ai",
		AuthHeader:    "Authorization",
		AuthScheme:    "bearer",
		DefaultAPIKey: "public",
		ImageURL:      "https://external.api.recraft.ai/v1/images/generations",
	},
	"azure": {
		BaseURL:    "",
		AuthHeader: "api-key",
		AuthScheme: "raw",
	},
	"jina-reader": {
		BaseURL:     "https://r.jina.ai",
		AuthHeader:  "Authorization",
		AuthScheme:  "bearer",
		FetchURL:    "https://r.jina.ai",
		FetchMethod: "GET",
	},
	"firecrawl": {
		BaseURL:    "https://api.firecrawl.com/v1",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		FetchURL:   "https://api.firecrawl.com/v1/scrape",
	},
	"freebuff": {
		BaseURL:    "https://www.codebuff.com/api/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		StaticHeaders: map[string]string{
			"User-Agent": "ai-sdk/openai-compatible/1.0/codebuff",
		},
	},

	"aws-polly": {
		BaseURL:    "https://polly.us-east-1.amazonaws.com/v1/speech",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"brave-search": {
		BaseURL:    "https://api.search.brave.com/res/v1/web/search",
		AuthHeader: "X-Subscription-Token",
		AuthScheme: "raw",
	},
	"cartesia": {
		BaseURL:    "https://api.cartesia.ai/tts/bytes",
		AuthHeader: "x-api-key",
		AuthScheme: "raw",
		TTSURL:     "https://api.cartesia.ai/tts/bytes",
	},
	"exa": {
		BaseURL:    "https://api.exa.ai/search",
		AuthHeader: "x-api-key",
		AuthScheme: "raw",
	},
	"huggingface": {
		BaseURL:    "https://api-inference.huggingface.co/models",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		ImageURL:   "https://api-inference.huggingface.co/models",
	},
	"inworld": {
		BaseURL:    "https://api.inworld.ai/tts/v1/voice",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		TTSURL:     "https://api.inworld.ai/tts/v1/voice",
	},
	"jina-ai": {
		BaseURL:    "https://api.jina.ai/v1/embeddings",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"linkup": {
		BaseURL:    "https://api.linkup.so/v1/search",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"perplexity-web": {
		BaseURL:    "https://www.perplexity.ai/rest/sse/perplexity_ask",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"playht": {
		BaseURL:    "https://api.play.ht/api/v2/tts/stream",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		TTSURL:     "https://api.play.ht/api/v2/tts/stream",
	},
	"runwayml": {
		BaseURL:    "https://api.dev.runwayml.com/v1",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		ImageURL:   "https://api.dev.runwayml.com/v1",
	},
	"searchapi": {
		BaseURL:    "https://www.searchapi.io/api/v1/search",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"serper": {
		BaseURL:    "https://google.serper.dev",
		AuthHeader: "x-api-key",
		AuthScheme: "raw",
	},
	"tavily": {
		BaseURL:    "https://api.tavily.com/search",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"xquik": {
		BaseURL:    "https://api.xquik.com/v1/x/search-tweets",
		AuthHeader: "x-api-key",
		AuthScheme: "raw",
	},
	"ollama-search": {
		BaseURL:    "https://ollama.com/api/web_search",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"zai-search": {
		BaseURL:    "https://api.z.ai/api/mcp/web_search",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"vertex": {
		BaseURL:    "https://aiplatform.googleapis.com/v1",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"vertex-partner": {
		BaseURL:    "https://aiplatform.googleapis.com/v1",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"voyage-ai": {
		BaseURL:    "https://api.voyageai.com/v1/embeddings",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"youcom": {
		BaseURL:    "https://ydc-index.io/v1/search",
		AuthHeader: "x-api-key",
		AuthScheme: "raw",
	},
	"qoder": {
		BaseURL:    "https://api3.qoder.sh/algo/api/v2/service/pro/sse/agent_chat_generation",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"grok-web": {
		BaseURL:    "https://grok.com/rest/app-chat/conversations/new",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},

	"sdwebui": {
		BaseURL:  "http://localhost:7860/sdapi/v1/txt2img",
		NoAuth:   true,
		ImageURL: "http://localhost:7860/sdapi/v1/txt2img",
	},
	"searxng": {
		BaseURL: "http://localhost:4000/search",
		NoAuth:  true,
	},
	"comfyui": {
		BaseURL:  "http://localhost:8188",
		NoAuth:   true,
		ImageURL: "http://localhost:8188",
	},
	"tortoise": {
		BaseURL: "http://localhost:5000/api/tts",
		NoAuth:  true,
		TTSURL:  "http://localhost:5000/api/tts",
	},
	"coqui": {
		BaseURL: "http://localhost:5002/api/tts",
		NoAuth:  true,
		TTSURL:  "http://localhost:5002/api/tts",
	},
	"edge-tts": {
		BaseURL: "",
		NoAuth:  true,
	},
	"google-tts": {
		BaseURL: "",
		NoAuth:  true,
	},
	"local-device": {
		BaseURL: "",
		NoAuth:  true,
	},
	"topaz": {
		BaseURL:    "https://api.topaz.sh",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"cursor": {
		BaseURL:    "https://api2.cursor.sh",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"gemini-cli": {
		BaseURL:    "https://daily-cloudcode-pa.googleapis.com/v1internal",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"google-pse": {
		BaseURL:    "https://www.googleapis.com/customsearch/v1",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"alims-intl": {
		BaseURL:    "https://dashscope-intl.aliyuncs.com/compatible-mode/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"api-airforce": {
		BaseURL:    "https://api.airforce/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		StaticHeaders: map[string]string{
			"HTTP-Referer": "https://endpoint-proxy.local",
			"X-Title":      "Endpoint Proxy",
		},
	},
	"baidu": {
		BaseURL:    "https://qianfan.baidubce.com/v2/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"bazaarlink": {
		BaseURL:    "https://bazaarlink.ai/api/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"bluesminds": {
		BaseURL:    "https://api.bluesminds.com/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"devin-cli": {
		BaseURL:    "devin://acp/stdio",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		// The registry files this as AuthType "none" (the credential lives in the
		// `devin` CLI's own login, not in a connection row). NoAuth is what lets
		// getConnectionForProvider build the virtual connection that carries the
		// provider's proxy-pool configuration, so without it a pool set for
		// devin-cli is stored and then ignored.
		NoAuth: true,
	},
	// agy-acp: no HTTP endpoint — the executor spawns the official agy CLI and
	// speaks ACP over stdio. NoAuth because the credential is the CLI's own
	// Google token, resolved per turn by the chat handler, not a connection key.
	"agy-acp": {
		BaseURL:    "agy-acp://acp/stdio",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"kilo-gateway": {
		BaseURL:    "https://api.kilo.ai/api/gateway/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"llm7": {
		BaseURL:    "https://api.llm7.io/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"morph": {
		BaseURL:    "https://api.morphllm.com/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"poolside": {
		BaseURL:    "https://inference.poolside.ai/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	// Nous Research Portal. A minted agent key (sk-...) or a Portal API key both
	// authenticate as a plain bearer against the OpenAI-compatible inference host.
	"nous": {
		BaseURL:    "https://inference-api.nousresearch.com/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"sambanova": {
		BaseURL:    "https://api.sambanova.ai/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"tencent": {
		BaseURL:    "https://api.hunyuan.cloud.tencent.com/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"tokenrouter": {
		BaseURL:    "https://api.tokenrouter.com/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	"trae": {
		BaseURL:    "https://core-normal.trae.ai/api/remote/v1",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		StaticHeaders: map[string]string{
			"X-Trae-Client-Type":     "web",
			"X-Preferenced-Language": "en",
			"Referer":                "https://solo.trae.ai/",
		},
	},
	"windsurf": {
		BaseURL:    "https://server.codeium.com/exa.language_server_pb.LanguageServerService/GetChatMessage",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		StaticHeaders: map[string]string{
			"Content-Type": "application/grpc-web+proto",
			"Accept":       "application/grpc-web+proto",
			"X-Grpc-Web":   "1",
		},
	},
	// Zed's RPC authenticates as "Authorization: <user_id> <access_token>" — no
	// bearer prefix. The executor joins both halves into the raw value, so the
	// scheme here must be raw; a bearer header is rejected as an invalid token.
	"zed": {
		BaseURL:    "https://cloud.zed.dev/completions",
		AuthHeader: "Authorization",
		AuthScheme: "raw",
		StaticHeaders: map[string]string{
			"content-type": "application/json",
		},
	},
	// TwinMind wraps Google/OpenAI/Anthropic models behind its own chat
	// endpoint: POST /api/chat (SSE), auth via a Firebase ID token that lives
	// one hour and is renewed forever from the stored refresh token. The
	// registry URL is the app host's models endpoint only for reference; the
	// chat path and the token refresh live in the executor and the OAuth
	// refresher respectively.
	"twinmind": {
		BaseURL:    "https://app.twinmind.com/api/chat",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	// perch exposes its free Starter models through the CLI's own internal
	// endpoint rather than an OpenAI-compatible route. One POST per turn: the
	// per-turn ticket the CLI fetches is single-use and not required — the
	// account JWT alone is accepted (measured 2026-10-23).
	"perch": {
		BaseURL:    "https://app.perchai.app/api/perch-terminal/model-call",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	},
	// Alysis Code is an OpenAI-compatible LLM gateway. The CLI's device login
	// (`alysis login`) hands out a long-lived static key (`slk_…`) that the
	// gateway meters server-side; there is nothing to refresh, so a connection
	// only stores the key. Upstream: AlysisAi/AlysisCode, src/alysis_code/alysis_cloud.py.
	//
	// One key serves three transports and the gateway rejects a model sent to
	// the wrong one ("Luna uses /v1/responses", "Sonnet uses /v1/messages").
	// ModelFormats mirrors the CLI's resolve_model_protocol (llm/factory.py).
	"alysis": {
		BaseURL:    "https://vzigujbcjjmpntxhmyvr.supabase.co/functions/v1/llm/v1/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
		ModelFormats: map[string]string{
			"gpt-6-luna":        FormatOpenAIResponses,
			"gpt-6.1-sol":       FormatOpenAIResponses,
			"claude-haiku-5-5":  FormatClaude,
			"claude-sonnet-5-5": FormatClaude,
		},
	},
}

// RetryableStatusCodes are HTTP status codes that trigger account fallback.
var RetryableStatusCodes = map[int]bool{
	http.StatusUnauthorized:       true, // 401
	http.StatusForbidden:          true, // 403 (Gemini/antigravity daily-quota errors can come as 403)
	http.StatusTooManyRequests:    true, // 429
	http.StatusBadGateway:         true, // 502
	http.StatusServiceUnavailable: true, // 503
	http.StatusGatewayTimeout:     true, // 504
	529:                           true, // 529 (Anthropic/Nace overloaded capacity)
}

// accountScopedProviders are providers whose upstream URL contains a value that
// only exists on the connection, not in the static registry.
var accountScopedProviders = map[string]bool{
	"cloudflare-ai": true,
}

// AccountScopedBaseURL builds a provider's base URL from connection-scoped
// data, returning "" when the provider does not need one or the data is
// missing. extraJSON is the connection's providerSpecificData as decoded
// key/value pairs.
//
// Cloudflare Workers AI is the reason this exists: its chat endpoint is
// /accounts/{accountId}/ai/v1/chat/completions, so the account id is part of the
// path. The registry used to build that URL from the CLOUDFLARE_ACCOUNT_ID
// environment variable, which is empty in a normal install — the request then
// went to /accounts//ai/... and 404ed even though the operator had already
// stored the account id on the connection.
func AccountScopedBaseURL(provider string, specific map[string]any) string {
	if !accountScopedProviders[provider] || specific == nil {
		return ""
	}
	accountID := ""
	for _, k := range []string{"accountId", "account_id", "accountID"} {
		if v, ok := specific[k].(string); ok && strings.TrimSpace(v) != "" {
			accountID = strings.TrimSpace(v)
			break
		}
	}
	if accountID == "" {
		return ""
	}
	return "https://api.cloudflare.com/client/v4/accounts/" + url.PathEscape(accountID) + "/ai/v1/chat/completions"
}
