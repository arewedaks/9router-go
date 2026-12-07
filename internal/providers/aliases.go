package providers

// ProviderAliasMap maps short aliases to canonical provider IDs.
var ProviderAliasMap = map[string]string{
	"aai":            "assemblyai",
	"ag":             "antigravity",
	"agcpy":          "agy-acp",
	"omr":            "omnirush",
	"orush":          "omnirush",
	"adc":            "adcode",
	"ar":             "agentrouter",
	"ali":            "alicode",
	"alys":           "alysis",
	"ali-tp":         "alitp-intl",
	"alii":           "alicode-intl",
	"alitp":          "alitp-intl",
	"ant":            "anthropic",
	"ark":            "volcengine-ark",
	"az":             "azure",
	"bb":             "blackbox",
	"bfl":            "black-forest-labs",
	"bpm":            "byteplus",
	"brave":          "brave-search",
	"cb":             "cerebras",
	"cbai":           "codebuddy-intl",
	"cc":             "claude",
	"cd":             "codebuddy-cn",
	"cf":             "cloudflare-ai",
	"ch":             "chutes",
	"cl":             "cline",
	"cmc":            "commandcode",
	"cp":             "clinepass",
	"cu":             "cursor",
	"cx":             "codex",
	"dg":             "deepgram",
	"ds":             "deepseek",
	"dai":            "deepai",
	"el":             "elevenlabs",
	"fal":            "fal-ai",
	"fb":             "freebuff",
	"zc":             "zcode",
	"fish":           "fish-audio",
	"fl":             "featherless",
	"fp":             "free-pi",
	"freepi":         "free-pi",
	"fw":             "fireworks",
	"gb":             "grok-cli",
	"gc":             "gemini-cli",
	"gcli":           "grok-cli",
	"gh":             "github",
	"gl":             "gitlab",
	"glmcn":          "glm-cn",
	"gpse":           "google-pse",
	"gq":             "groq",
	"grok-build":     "grok-cli",
	"gw":             "grok-web",
	"hf":             "huggingface",
	"hyp":            "hyperbolic",
	"if":             "iflow",
	"jina":           "jina-ai",
	"kc":             "kilocode",
	"km":             "kimi",
	"kr":             "kiro",
	"mimo":           "xiaomi-mimo",
	"mm":             "minimax",
	"mmf":            "mimo-free",
	"nb":             "nanobanana",
	"ne":             "nebius",
	"nc":             "nace",
	"drex":           "nace",
	"nv":             "nvidia",
	"ns":             "nous",
	"oa":             "openai",
	"oc":             "opencode",
	"ocg":            "opencode-go",
	"or":             "openrouter",
	"pa":             "perplexity-agent",
	"polly":          "aws-polly",
	"pplx":           "perplexity",
	"pplx-agent":     "perplexity-agent",
	"pplx-responses": "perplexity-agent",
	"pw":             "perplexity-web",
	"qd":             "qoder",
	"runway":         "runwayml",
	"stability":      "stability-ai",
	"tg":             "together",
	"vali":           "volcengine-ark",
	"vercel":         "vercel-ai-gateway",
	"vn":             "venice",
	"xmtp":           "xiaomi-tokenplan",
	"af":             "api-airforce",
	"bzl":            "bazaarlink",
	"bm":             "bluesminds",
	"dv":             "devin-cli",
	"hunyuan":        "tencent",
	"kgw":            "kilo-gateway",
	"qianfan":        "baidu",
	"samba":          "sambanova",
	"tr":             "trae",
	"tm":             "twinmind",
	"pch":            "perch",
	"perchai":        "perch",
	"ws":             "windsurf",
	"xq":             "xquik",
	"zd":             "zed",
	"wb":             "workbuddy",
}

// ResolveAlias returns the canonical provider ID for an alias, or the alias itself if not found.
func ResolveAlias(alias string) string {
	if canonical, ok := ProviderAliasMap[alias]; ok {
		return canonical
	}
	return alias
}

// ProviderToAliasMap maps canonical provider IDs to their primary short alias.
var ProviderToAliasMap = map[string]string{}

// preferredProviderAliases pins the alias GetProviderAlias must return when a
// canonical id has more than one. Without it the winner is whichever map entry
// the (deliberately randomised) range reached first, so /v1/models served a
// different prefix on every restart — nace appeared as nc/, drex/ and nace/
// across three deploys of the same build. For nace the flip also collided with
// its own model ids: the alias "drex" produced "drex/drex-v2.0".
//
// A provider with a single alias needs no entry here.
var preferredProviderAliases = map[string]string{
	"nace": "nc", // alias "drex" collides with the drex-* model ids
	// free-pi publishes two aliases ("fp" and "freepi"), so without this the
	// winner is whichever map iteration reached first. That is not cosmetic here:
	// the imported model cache is keyed by whichever alias the importer resolved,
	// and /v1/models renders under whichever alias this returns, so a flip
	// between the two makes an imported catalogue invisible — the exact failure
	// nace hit. "fp" is the short form the provider's own CLI conventions use.
	"free-pi": "fp",
}

func init() {
	for canonical, preferred := range preferredProviderAliases {
		// Only honoured when the alias actually resolves to that provider, so a
		// typo here cannot invent a mapping.
		if ProviderAliasMap[preferred] == canonical {
			ProviderToAliasMap[canonical] = preferred
		}
	}
	for alias, provider := range ProviderAliasMap {
		if _, exists := ProviderToAliasMap[provider]; !exists {
			ProviderToAliasMap[provider] = alias
		}
	}
}

// GetProviderAlias returns the primary short alias for a canonical provider ID, or providerID itself.
func GetProviderAlias(providerID string) string {
	if alias, ok := ProviderToAliasMap[providerID]; ok && alias != "" {
		return alias
	}
	return providerID
}

// AliasesFor returns every known short key that resolves to the given
// canonical provider ID. Useful when a cache (e.g. cachedProviderModels) was
// populated using short aliases ("ag") rather than the canonical ID.
func AliasesFor(canonical string) []string {
	var out []string
	for alias, target := range ProviderAliasMap {
		if target == canonical && alias != canonical {
			out = append(out, alias)
		}
	}
	return out
}
