package providers

// ProviderModels maps provider aliases/IDs to their supported models in 9router.
// Ported from open-sse/providers/registry.
var ProviderModels = map[string][]string{
	"af":           {"gpt-oss-120b", "gpt-oss-20b", "kimi-k2.7-code"},
	"ag":           {"gemini-3.8-flash-high", "gemini-3.8-flash-medium", "gemini-3.8-flash-low", "gemini-3.8-flash", "gemini-3.7-flash-high", "gemini-3.7-flash-medium", "gemini-3.7-flash-low", "gemini-3.6-flash-high", "gemini-3.6-flash-medium", "gemini-3.6-flash-low", "gemini-3.5-flash-high", "gemini-3-flash-agent", "gemini-3.5-flash-low", "gemini-3.5-flash-extra-low", "gemini-pro-agent", "gemini-3.1-pro-low", "claude-sonnet-4-6", "claude-opus-4-6-thinking", "gpt-oss-120b-medium", "gemini-3-flash", "gemini-3.1-flash-image"},
	"alicode":      {"qwen3.5-plus", "kimi-k2.5", "glm-5", "MiniMax-M2.5", "qwen3-max-2026-01-23", "qwen3-coder-next", "qwen3-coder-plus", "glm-4.7"},
	"alicode-intl": {"qwen3.5-plus", "kimi-k2.5", "glm-5", "MiniMax-M2.5", "qwen3-coder-next", "qwen3-coder-plus", "glm-4.7"},
	"alims-intl":   {"qwen3.5-plus", "kimi-k2.5", "glm-5", "MiniMax-M2.5", "qwen3-coder-next", "qwen3-coder-plus", "glm-4.7"},
	"alitp-intl":   {"qwen3.8-max-preview", "qwen3.7-max", "qwen3.7-plus", "qwen3.6-flash", "glm-5.2", "deepseek-v4-pro"},
	// The 4 ids the live gateway serves today (GET .../llm/v1/models, 2026-10-24).
	// A paid platform key may additionally reach spec-only ids such as
	// gpt-6.1-sol, but they 400 "Unknown hosted model" on free credits, so they
	// are deliberately absent.
	"alysis":            {"deepseek-flash", "glm-5.3-flash", "gpt-6-luna", "claude-haiku-5-5"},
	"anthropic":         {"claude-sonnet-4-20250514", "claude-opus-4-20250514", "claude-3-5-sonnet-20241022"},
	"antigravity":       {"gemini-3.8-flash-high", "gemini-3.8-flash-medium", "gemini-3.8-flash-low", "gemini-3.8-flash", "gemini-3.7-flash-high", "gemini-3.7-flash-medium", "gemini-3.7-flash-low", "gemini-3.6-flash-high", "gemini-3.6-flash-medium", "gemini-3.6-flash-low", "gemini-3.5-flash-high", "gemini-3-flash-agent", "gemini-3.5-flash-low", "gemini-3.5-flash-extra-low", "gemini-pro-agent", "gemini-3.1-pro-low", "claude-sonnet-4-6", "claude-opus-4-6-thinking", "gpt-oss-120b-medium", "gemini-3-flash", "gemini-3.1-flash-image"},
	"api-airforce":      {"gpt-oss-120b", "gpt-oss-20b", "kimi-k2.7-code"},
	"assemblyai":        {"universal-3-pro", "universal-2", "best", "nano"},
	"aws-polly":         {"standard", "neural", "long-form", "generative"},
	"baidu":             {"deepseek-v4-pro", "deepseek-v4-flash", "glm-5.2", "glm-5.1", "kimi-k2.6", "qwen3.5-397b-a17b", "qwen3.5-27b"},
	"bazaarlink":        {"auto:free", "claude-opus-4.7", "claude-sonnet-4.6", "claude-haiku-4.5", "gpt-5.5", "gpt-5.4", "gpt-5.4-mini", "gpt-5.4-nano", "grok-4.3", "grok-4.20", "gemini-3.1-pro-preview", "gemini-3-flash-preview", "gemini-3.1-flash-lite-preview", "kimi-k2.6", "kimi-k2.5", "glm-5.1", "glm-5", "mimo-v2.5-pro", "mimo-v2.5", "minimax-m3", "minimax-m2.7", "minimax-m2.5", "qwen3.6-plus", "nemotron-3-super-120b-a12b"},
	"black-forest-labs": {"flux-pro-1.1", "flux-pro-1.1-ultra", "flux-pro", "flux-dev", "flux-kontext-pro", "flux-kontext-max"},
	"blackbox":          {"claude-fable-5", "claude-opus-4.8", "claude-sonnet-4.6", "gpt-5.5", "gpt-5.4-pro", "gpt-5.4", "gpt-5.3-codex", "gpt-5.4-nano", "deepseek-v4-flash", "grok-4.3"},
	"bluesminds":        {"gpt-4.1", "gpt-4.1-mini", "gpt-4.1-nano", "claude-sonnet-4-5", "claude-haiku-4-5", "gemini-2.0-flash", "gemini-2.0-flash-exp", "qwen-turbo", "kimi-k2", "kimi-k2-thinking", "glm-4.7", "minimax-m2.5", "claude-opus-4-5", "gemini-2.5-pro"},
	"bm":                {"gpt-4.1", "gpt-4.1-mini", "gpt-4.1-nano", "claude-sonnet-4-5", "claude-haiku-4-5", "gemini-2.0-flash", "gemini-2.0-flash-exp", "qwen-turbo", "kimi-k2", "kimi-k2-thinking", "glm-4.7", "minimax-m2.5", "claude-opus-4-5", "gemini-2.5-pro"},
	"byteplus":          {"seed-2-0-pro-260328", "seed-2-0-code-preview-260328", "seed-2-0-mini-260215", "seed-2-0-lite-260228", "kimi-k2-thinking-251104", "glm-4-7-251222", "gpt-oss-120b-250805"},
	"bzl":               {"auto:free", "claude-opus-4.7", "claude-sonnet-4.6", "claude-haiku-4.5", "gpt-5.5", "gpt-5.4", "gpt-5.4-mini", "gpt-5.4-nano", "grok-4.3", "grok-4.20", "gemini-3.1-pro-preview", "gemini-3-flash-preview", "gemini-3.1-flash-lite-preview", "kimi-k2.6", "kimi-k2.5", "glm-5.1", "glm-5", "mimo-v2.5-pro", "mimo-v2.5", "minimax-m3", "minimax-m2.7", "minimax-m2.5", "qwen3.6-plus", "nemotron-3-super-120b-a12b"},
	"cartesia":          {"sonic-2", "sonic-3"},
	"cbai":              {"glm-5.2", "glm-5.1", "glm-5.0", "glm-5.0-turbo", "glm-5v-turbo", "glm-4.7", "minimax-m3", "minimax-m2.7", "kimi-k2.7", "kimi-k2.6", "kimi-k2.5", "hy3-preview", "deepseek-v4-pro", "deepseek-v4-flash", "deepseek-v3-2-volc"},
	"cbcn":              {"glm-5.2", "glm-5.1", "glm-5v-turbo", "minimax-m3", "kimi-k2.7", "kimi-k2.6", "hy3", "hy4-preview", "glm-5.3", "glm-5.3-flash", "kimi-k3-1", "deepseek-v4-pro", "deepseek-v4.1-flash"},
	"cc":                {"claude-opus-5", "claude-fable-5-1", "claude-fable-5", "claude-sonnet-5", "claude-haiku-4-5-20251001"},
	"cerebras":          {"gpt-oss-120b", "zai-glm-4.7", "llama-3.3-70b", "llama-4-scout-17b-16e-instruct", "qwen-3-235b-a22b-instruct-2507", "qwen-3-32b"},
	"cl":                {"anthropic/claude-opus-4.7", "anthropic/claude-sonnet-4.6", "anthropic/claude-opus-4.6", "openai/gpt-5.3-codex", "openai/gpt-5.4", "google/gemini-3.1-pro-preview", "google/gemini-3.1-flash-lite-preview", "kwaipilot/kat-coder-pro"},
	"claude":            {"claude-opus-5", "claude-fable-5-1", "claude-fable-5", "claude-sonnet-5", "claude-haiku-4-5-20251001"},
	"cline":             {"anthropic/claude-opus-4.7", "anthropic/claude-sonnet-4.6", "anthropic/claude-opus-4.6", "openai/gpt-5.3-codex", "openai/gpt-5.4", "google/gemini-3.1-pro-preview", "google/gemini-3.1-flash-lite-preview", "kwaipilot/kat-coder-pro"},
	// The gateway's public GET /v1/models (clixad 0.0.1-beta.50) lists 14 ids
	// in cheap/mid/premium tiers. Five are free (daily allowance):
	// gpt-5-nano, gemini-2.5-flash-lite, claude-haiku-5.5, deepseek-v4-flash
	// and gemini-3.5-flash-lite. Retired ids (claude-opus-5->claude-opus-5.5,
	// kimi-k2->claude-haiku-5.5, gpt-5.2/gpt-5.5->gpt-6-sol,
	// gemini-3.6-flash->gemini-3.8-flash,
	// gemini-3.1-flash-lite->gemini-3.5-flash-lite, claude-sonnet-5->
	// claude-sonnet-5.5, claude-haiku-4.5->claude-haiku-5.5) are not
	// advertised. The rest are metered by the same ad-fundable credits.
	"clixad":         {"gpt-5-nano", "gemini-2.5-flash-lite", "claude-haiku-5.5", "deepseek-v4-flash", "gemini-3.5-flash-lite", "glm-5.3-flash", "kimi-k2.5", "gemini-3.8-flash", "kimi-k2.7-code", "claude-sonnet-5.5", "gpt-6-sol", "kimi-k3", "claude-opus-5.5", "claude-fable-5.1"},
	"clinepass":      {"cline-pass/glm-5.2", "cline-pass/kimi-k2.7-code", "cline-pass/kimi-k2.6", "cline-pass/deepseek-v4-pro", "cline-pass/deepseek-v4-flash", "cline-pass/mimo-v2.5", "cline-pass/mimo-v2.5-pro", "cline-pass/minimax-m3", "cline-pass/qwen3.7-max", "cline-pass/qwen3.7-plus"},
	"cloudflare-ai":  {"@cf/meta/llama-3.2-1b-instruct", "@cf/meta/llama-3.2-3b-instruct", "@cf/meta/llama-3.1-8b-instruct-fp8-fast", "@cf/meta/llama-3.1-8b-instruct-awq", "@cf/mistralai/mistral-small-3.1-24b-instruct", "@cf/meta/llama-3.1-70b-instruct-fp8-fast", "@cf/meta/llama-3.3-70b-instruct-fp8-fast", "@cf/deepseek-ai/deepseek-r1-distill-qwen-32b", "@cf/moonshotai/kimi-k2.5", "@cf/moonshotai/kimi-k2.6", "@cf/zai-org/glm-4.7-flash", "@cf/qwen/qwq-32b", "@cf/qwen/qwen2.5-coder-32b-instruct", "@cf/black-forest-labs/flux-2-klein-9b", "@cf/black-forest-labs/flux-2-klein-4b", "@cf/black-forest-labs/flux-2-dev", "@cf/leonardo/lucid-origin", "@cf/leonardo/phoenix-1.0", "@cf/black-forest-labs/flux-1-schnell", "@cf/bytedance/stable-diffusion-xl-lightning", "@cf/lykon/dreamshaper-8-lcm", "@cf/runwayml/stable-diffusion-v1-5-img2img", "@cf/runwayml/stable-diffusion-v1-5-inpainting", "@cf/stabilityai/stable-diffusion-xl-base-1.0"},
	"codebuddy-cn":   {"glm-5.2", "glm-5.1", "glm-5v-turbo", "minimax-m3", "kimi-k2.7", "kimi-k2.6", "hy3", "hy4-preview", "glm-5.3", "glm-5.3-flash", "kimi-k3-1", "deepseek-v4-pro", "deepseek-v4.1-flash"},
	"codebuddy-intl": {"glm-5.2", "glm-5.1", "glm-5.0", "glm-5.0-turbo", "glm-5v-turbo", "glm-4.7", "minimax-m3", "minimax-m2.7", "kimi-k2.7", "kimi-k2.6", "kimi-k2.5", "hy3-preview", "deepseek-v4-pro", "deepseek-v4-flash", "deepseek-v3-2-volc"},
	// The 8 models a live WorkBuddy account actually served (probed one by one);
	// the CodeBuddy catalogue above still lists ids its gateway now rejects.
	// Probed one by one against a live WorkBuddy account (2026-10-23, one
	// request per model). 32 candidates went in; 15 answered 200. The rest are
	// either rejected (11102 "service info not found") or rate-limited
	// (14003, which is transient and must not be recorded as dead).
	//
	// glm-5.0 is the one unresolved id: it answered 14003 on every attempt, so it
	// is left out rather than guessed at — seeding an id that turns out to be
	// dead is worse than seeding fewer models.
	//
	// step-5-preview and hy4-preview are live but were never in any catalogue
	// before this probe, which is why they never appeared in Import.
	"workbuddy":   {"glm-5.3", "glm-5.3-flash", "glm-5.2", "glm-5.1", "glm-5v-turbo", "claude-opus-4.6", "claude-sonnet-4.6", "minimax-m3", "kimi-k2.8-preview", "kimi-k2.7", "kimi-k2.6", "kimi-k2.5", "hy4-preview", "hy3", "step-5-preview", "deepseek-v4.1-flash"},
	"wb":          {"glm-5.3", "glm-5.3-flash", "glm-5.2", "glm-5.1", "glm-5v-turbo", "claude-opus-4.6", "claude-sonnet-4.6", "minimax-m3", "kimi-k2.8-preview", "kimi-k2.7", "kimi-k2.6", "kimi-k2.5", "hy4-preview", "hy3", "step-5-preview", "deepseek-v4.1-flash"},
	"codex":       {"gpt-6-astra", "gpt-5.6-sol", "gpt-5.6-sol-review", "gpt-5.6-terra", "gpt-5.6-terra-review", "gpt-5.6-luna", "gpt-5.6-luna-review", "gpt-5.5", "gpt-5.5-review", "gpt-5.4", "gpt-5.4-review", "gpt-5.4-mini", "gpt-5.4-mini-review", "gpt-5.3-codex-spark", "gpt-5.3-codex-spark-review", "gpt-5.6-sol-image", "gpt-5.6-terra-image", "gpt-5.6-luna-image", "gpt-5.5-image", "gpt-5.4-image", "gpt-5.3-image"},
	"cohere":      {"command-r-plus-08-2024", "command-r-08-2024", "command-a-03-2025"},
	"comfyui":     {"flux-dev", "sdxl"},
	"commandcode": {"deepseek/deepseek-v4-pro", "deepseek/deepseek-v4-flash", "moonshotai/Kimi-K2.6", "moonshotai/Kimi-K2.5", "zai-org/GLM-5.1", "zai-org/GLM-5", "MiniMaxAI/MiniMax-M2.7", "MiniMaxAI/MiniMax-M2.5", "Qwen/Qwen3.6-Max-Preview", "Qwen/Qwen3.6-Plus", "stepfun/Step-3.5-Flash"},
	"coqui":       {"tts_models/en/ljspeech/tacotron2-DDC"},
	"cu":          {"default", "claude-4.5-opus-high-thinking", "claude-4.5-opus-high", "claude-4.5-sonnet-thinking", "claude-4.5-sonnet", "claude-4.5-haiku", "claude-4.5-opus", "gpt-5.2-codex", "claude-4.6-opus-max", "claude-4.6-sonnet-medium-thinking", "kimi-k2.5", "gemini-3-flash-preview", "gpt-5.2", "gpt-5.3-codex"},
	"cursor":      {"default", "claude-4.5-opus-high-thinking", "claude-4.5-opus-high", "claude-4.5-sonnet-thinking", "claude-4.5-sonnet", "claude-4.5-haiku", "claude-4.5-opus", "gpt-5.2-codex", "claude-4.6-opus-max", "claude-4.6-sonnet-medium-thinking", "kimi-k2.5", "gemini-3-flash-preview", "gpt-5.2", "gpt-5.3-codex"},
	"cx":          {"gpt-6-astra", "gpt-5.6-sol", "gpt-5.6-sol-review", "gpt-5.6-terra", "gpt-5.6-terra-review", "gpt-5.6-luna", "gpt-5.6-luna-review", "gpt-5.5", "gpt-5.5-review", "gpt-5.4", "gpt-5.4-review", "gpt-5.4-mini", "gpt-5.4-mini-review", "gpt-5.3-codex-spark", "gpt-5.3-codex-spark-review", "gpt-5.6-sol-image", "gpt-5.6-terra-image", "gpt-5.6-luna-image", "gpt-5.5-image", "gpt-5.4-image", "gpt-5.3-image"},
	"deepgram":    {"nova-3", "nova-2", "whisper-large", "nova"},
	// DeepAI Code's managed lane. The first two are the free (theosPerRequest
	// "0") ids; the rest are the premier ones and cost Theos per request.
	// Read from GET https://api.deepai.org/deepai_code/models on 2026-12-15 —
	// the endpoint is GET, not POST (POST answers 403), which is why a POST
	// fetcher showed the raw 403 page.
	"deepai": {
		"glm-5.3-flash", "deepseek-v4.1-flash", "qwen-4-35b-a3b", "minimax-m3.1-flash",
		"muse-ember", "gpt-6-luna", "claude-haiku-5-5", "mimo-2.6-flash",
		"inkling-2-mini", "glyph-cluster", "deepai-cyber", "deepseek-v4.1-flash-1214",
		"mimo-2.6-pro", "minimax-m3", "deepseek-v4.1-flash-fast", "ergo-1.0",
		"gpt-6.2-sol", "gemini-4-neon", "glm-5.3", "kimi-k3", "kimi-k3.1-pro",
		"minimax-m4", "step-5", "glm-5.4", "muse-spark-1.3", "gemini-4-hydrogen",
		"gemini-4-carbon", "claude-sonnet-5-5", "claude-opus-5-5", "muse-wonder",
		"qwen-3.8-max-prime", "claude-fable-5-2", "gpt-6.3-astra",
	},
	"deepseek":    {"deepseek-v4-pro", "deepseek-v4-pro-max", "deepseek-v4-pro-none", "deepseek-v4-flash", "deepseek-v4-flash-vision-exp", "deepseek-chat", "deepseek-reasoner"},
	"deepinfra":   {"anthropic/claude-4-opus", "anthropic/claude-4-sonnet", "openai/gpt-oss-120b", "openai/gpt-oss-20b", "google/gemma-4-31B-it", "google/gemma-4-26B-A4B-it", "nvidia/NVIDIA-Nemotron-3-Super-120B-A12B", "nvidia/Nemotron-3-Nano-Omni-30B-A3B-Reasoning", "meta-llama/Llama-4-Maverick-17B-128E-Instruct-FP8", "meta-llama/Llama-4-Scout-17B-16E-Instruct", "meta-llama/Llama-3.3-70B-Instruct-Turbo", "NousResearch/Hermes-3-Llama-3.1-405B", "deepseek-ai/DeepSeek-V4-Pro", "deepseek-ai/DeepSeek-V4-Flash", "zai-org/GLM-5.1", "moonshotai/Kimi-K2.6", "MiniMaxAI/MiniMax-M2.5", "Qwen/Qwen3.6-35B-A3B", "Qwen/Qwen3.5-397B-A17B", "Qwen/Qwen3.5-122B-A10B", "XiaomiMiMo/MiMo-V2.5-Pro", "XiaomiMiMo/MiMo-V2.5"},
	"agentrouter": {"claude-opus-4-6", "claude-opus-4-8", "glm-5.2", "gpt-5.5", "gpt-5.6-sol", "kimi-k3"},
	"zcode":       {"glm-5.3", "glm-5.3-flash"},
	"zenmux":      {"gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.5", "gpt-5.4", "gpt-4o", "claude-sonnet-4-6", "claude-opus-4-8", "claude-haiku-4-5", "deepseek-v4-pro", "deepseek-v4-flash", "gemini-3.5-flash", "gemini-3.1-pro-preview", "kimi-k3-free", "kimi-k3", "step-3.7-flash-free", "qwen3.7-plus", "glm-5.2", "minimax-m3"},
	"zc":          {"glm-5.3", "glm-5.3-flash"},
	"agy-acp":     {"gemini-4-hydrogen-high", "gemini-4-hydrogen-medium", "gemini-4-hydrogen-low", "gemini-4-neon-high", "gemini-4-neon-medium", "gemini-4-neon-low", "gemini-4-carbon-high", "gemini-4-carbon-medium", "gemini-4-carbon-low", "gemini-3.8-flash-high", "gemini-3.8-flash-medium", "gemini-3.8-flash-low", "gemini-3.1-pro-high", "gemini-3.1-pro-low", "claude-sonnet-5-5-high", "claude-sonnet-5-5-medium", "claude-opus-5-5-high", "claude-opus-5-5-medium"},
	"devin-cli":   {"swe-1.6-fast", "swe-1.6", "swe-1.5-fast", "swe-1.5", "claude-opus-4.7-max", "claude-opus-4.7-high", "claude-opus-4.7-medium", "claude-opus-4.7-low", "claude-sonnet-4.6-thinking-1m", "claude-sonnet-4.6-thinking", "claude-sonnet-4.6", "claude-opus-4.6-thinking", "claude-opus-4.6", "claude-sonnet-4.5", "claude-haiku-4.5", "gpt-5.5-xhigh", "gpt-5.5-high", "gpt-5.5-medium", "gpt-5.5-low", "gpt-5.4-high", "gpt-5.4-medium", "gpt-5.4-low", "gpt-5.3-codex-high", "gpt-5.3-codex-medium", "gpt-5.3-codex-low", "gpt-5.2-high", "gpt-5.2-medium", "gpt-5.2-low", "gemini-3.1-pro-high", "gemini-3.1-pro-low", "gemini-3.0-flash-high", "gemini-2.5-pro", "deepseek-v4", "kimi-k2.6", "glm-5.1"},
	"dv":          {"swe-1.6-fast", "swe-1.6", "swe-1.5-fast", "swe-1.5", "claude-opus-4.7-max", "claude-opus-4.7-high", "claude-opus-4.7-medium", "claude-opus-4.7-low", "claude-sonnet-4.6-thinking-1m", "claude-sonnet-4.6-thinking", "claude-sonnet-4.6", "claude-opus-4.6-thinking", "claude-opus-4.6", "claude-sonnet-4.5", "claude-haiku-4.5", "gpt-5.5-xhigh", "gpt-5.5-high", "gpt-5.5-medium", "gpt-5.5-low", "gpt-5.4-high", "gpt-5.4-medium", "gpt-5.4-low", "gpt-5.3-codex-high", "gpt-5.3-codex-medium", "gpt-5.3-codex-low", "gpt-5.2-high", "gpt-5.2-medium", "gpt-5.2-low", "gemini-3.1-pro-high", "gemini-3.1-pro-low", "gemini-3.0-flash-high", "gemini-2.5-pro", "deepseek-v4", "kimi-k2.6", "glm-5.1"},
	"el":          {"eleven_multilingual_v2", "eleven_turbo_v2_5"},
	"elevenlabs":  {"eleven_multilingual_v2", "eleven_turbo_v2_5"},
	"fal-ai":      {"fal-ai/flux/schnell", "fal-ai/flux/dev", "fal-ai/flux-pro/v1.1", "fal-ai/flux-pro/v1.1-ultra", "fal-ai/recraft-v3", "fal-ai/ideogram/v2", "fal-ai/stable-diffusion-v35-large"},
	"featherless": {"deepseek-ai/DeepSeek-V4-Pro", "deepseek-ai/DeepSeek-V4-Flash", "zai-org/GLM-5.2", "zai-org/GLM-5.1", "moonshotai/Kimi-K2.7-Code", "moonshotai/Kimi-K2.6", "moonshotai/Kimi-K2.5"},
	"fb":          {"deepseek/deepseek-v4-flash", "deepseek/deepseek-v4-pro", "mimo/mimo-v2.5", "minimax/minimax-m3", "openai/gpt-5.6-luna", "z-ai/glm-5.2", "z-ai/glm-5.3-flash", "upstage/solar-pro4", "meta/muse-spark-1.2-contributor", "anthropic/claude-fable-5"},
	"freebuff":    {"deepseek/deepseek-v4-flash", "deepseek/deepseek-v4-pro", "mimo/mimo-v2.5", "minimax/minimax-m3", "openai/gpt-5.6-luna", "z-ai/glm-5.2", "z-ai/glm-5.3-flash", "upstage/solar-pro4", "meta/muse-spark-1.2-contributor", "anthropic/claude-fable-5"},
	// free-pi publishes bare ids (no vendor prefix) at /client-version; the ids
	// below were read from the live endpoint on 2026-12-20 (deepseek-v4-flash
	// was retired upstream by then). The upstream commit seeded
	// "deepseek/deepseek-v4-flash", which free-pi has never served — the
	// first request would have answered model_not_found before the catalogue
	// import ran.
	"free-pi":      {"particle", "deepseek-v4.1-flash", "glm-5.3-flash", "deepseek-v4.1-flash-1017-ultrafast", "deepseek-v4-pro", "mimo-v2.6-flash", "kimi-k3.1-pro", "glm-4.7-flash-heretic"},
	"fp":           {"particle", "deepseek-v4.1-flash", "glm-5.3-flash", "deepseek-v4.1-flash-1017-ultrafast", "deepseek-v4-pro", "mimo-v2.6-flash", "kimi-k3.1-pro", "glm-4.7-flash-heretic"},
	"freepi":       {"particle", "deepseek-v4.1-flash", "glm-5.3-flash", "deepseek-v4.1-flash-1017-ultrafast", "deepseek-v4-pro", "mimo-v2.6-flash", "kimi-k3.1-pro", "glm-4.7-flash-heretic"},
	"fireworks":    {"accounts/fireworks/models/deepseek-v3p1", "accounts/fireworks/models/llama-v3p3-70b-instruct", "accounts/fireworks/models/qwen3-235b-a22b", "nomic-ai/nomic-embed-text-v1.5"},
	"fish":         {"s2.1-pro-free", "s2.1-pro", "s2-pro", "s1"},
	"fish-audio":   {"s2.1-pro-free", "s2.1-pro", "s2-pro", "s1"},
	"gc":           {"gemini-3.1-pro-preview", "gemini-3-pro-preview", "gemini-3-flash-preview", "gemini-3.1-flash-lite-preview", "gemini-2.5-pro", "gemini-2.5-flash", "gemini-2.5-flash-lite"},
	"gcli":         {"grok-4.5", "grok-4.5-high", "grok-4.5-medium", "grok-4.5-low"},
	"gemini":       {"gemini-3.8-flash", "gemini-3.7-flash", "gemini-3.6-flash", "gemini-3.5-flash-lite", "gemini-3.1-pro-preview", "gemini-3.1-flash-lite-preview", "gemini-3-flash-preview", "gemini-2.5-pro", "gemini-2.5-flash", "gemini-2.5-flash-lite", "gemma-4-31b-it", "gemini-embedding-2-preview", "gemini-embedding-001", "text-embedding-005", "text-embedding-004", "gemini-3.1-flash-image-preview", "gemini-3-pro-image-preview", "gemini-2.5-flash-image", "gemini-2.5-pro", "gemini-2.5-flash", "gemini-2.5-flash-lite", "gemini-2.0-flash", "gemini-3.1-flash-tts-preview", "gemini-2.5-flash-preview-tts", "gemini-2.5-pro-preview-tts", "embedding-001"},
	"gemini-cli":   {"gemini-3.1-pro-preview", "gemini-3-pro-preview", "gemini-3-flash-preview", "gemini-3.1-flash-lite-preview", "gemini-2.5-pro", "gemini-2.5-flash", "gemini-2.5-flash-lite"},
	"gh":           {"gpt-5.2", "gpt-5.2-codex", "gpt-5.3-codex", "gpt-5.4", "gpt-5.4-mini", "claude-haiku-4.5", "claude-opus-4.5", "claude-sonnet-4.5", "claude-sonnet-4.6", "claude-opus-4.6", "claude-opus-4.7", "gemini-2.5-pro", "gemini-3-flash-preview", "gemini-3.1-pro-preview", "grok-code-fast-1", "oswe-vscode-prime", "goldeneye-free-auto", "text-embedding-3-small", "text-embedding-3-large"},
	"github":       {"gpt-5.2", "gpt-5.2-codex", "gpt-5.3-codex", "gpt-5.4", "gpt-5.4-mini", "claude-haiku-4.5", "claude-opus-4.5", "claude-sonnet-4.5", "claude-sonnet-4.6", "claude-opus-4.6", "claude-opus-4.7", "gemini-2.5-pro", "gemini-3-flash-preview", "gemini-3.1-pro-preview", "grok-code-fast-1", "oswe-vscode-prime", "goldeneye-free-auto", "text-embedding-3-small", "text-embedding-3-large"},
	"glm":          {"glm-5.3", "glm-5.3-flash", "glm-5.2", "glm-5.1", "glm-5-turbo", "glm-5", "glm-4.7", "glm-4.6v"},
	"glm-cn":       {"glm-5.3", "glm-5.3-flash", "glm-5.2", "glm-5.1", "glm-5-turbo", "glm-5", "glm-4.7", "glm-4.6v", "glm-4.6", "glm-4.5-air"},
	"grok-cli":     {"grok-4.5", "grok-4.5-high", "grok-4.5-medium", "grok-4.5-low"},
	"grok-web":     {"grok-3", "grok-3-mini", "grok-3-thinking", "grok-4", "grok-4-mini", "grok-4-thinking", "grok-4-heavy", "grok-4.1-mini", "grok-4.1-fast", "grok-4.1-expert", "grok-4.1-thinking", "grok-4.2"},
	"groq":         {"llama-3.3-70b-versatile", "meta-llama/llama-4-maverick-17b-128e-instruct", "qwen/qwen3-32b", "openai/gpt-oss-120b", "whisper-large-v3", "whisper-large-v3-turbo", "distil-whisper-large-v3-en"},
	"huggingface":  {"black-forest-labs/FLUX.1-schnell", "stabilityai/stable-diffusion-xl-base-1.0", "openai/whisper-large-v3", "openai/whisper-small"},
	"hunyuan":      {"hunyuan-turbos-latest", "hunyuan-t1-latest"},
	"hyperbolic":   {"Qwen/QwQ-32B", "deepseek-ai/DeepSeek-R1", "deepseek-ai/DeepSeek-V3", "meta-llama/Llama-3.3-70B-Instruct", "meta-llama/Llama-3.2-3B-Instruct", "Qwen/Qwen2.5-72B-Instruct", "Qwen/Qwen2.5-Coder-32B-Instruct", "NousResearch/Hermes-3-Llama-3.1-70B"},
	"if":           {"qwen3-coder-plus", "qwen3-max", "qwen3-vl-plus", "qwen3-max-preview", "qwen3-235b", "qwen3-235b-a22b-instruct", "qwen3-235b-a22b-thinking-2507", "qwen3-32b", "kimi-k2", "deepseek-v3.2", "deepseek-v3.1", "deepseek-v3", "deepseek-r1", "glm-4.7", "iflow-rome-30ba3b"},
	"iflow":        {"qwen3-coder-plus", "qwen3-max", "qwen3-vl-plus", "qwen3-max-preview", "qwen3-235b", "qwen3-235b-a22b-instruct", "qwen3-235b-a22b-thinking-2507", "qwen3-32b", "kimi-k2", "deepseek-v3.2", "deepseek-v3.1", "deepseek-v3", "deepseek-r1", "glm-4.7", "iflow-rome-30ba3b"},
	"inworld":      {"inworld-tts-1.5-mini", "inworld-tts-1.5-max"},
	"jina":         {"jina-embeddings-v3", "jina-embeddings-v2-base-en", "jina-embeddings-v2-base-code"},
	"jina-ai":      {"jina-embeddings-v3", "jina-embeddings-v2-base-en", "jina-embeddings-v2-base-code"},
	"kc":           {"anthropic/claude-sonnet-4-20250514", "anthropic/claude-opus-4-20250514", "google/gemini-2.5-pro", "google/gemini-2.5-flash", "openai/gpt-4.1", "openai/o3", "deepseek/deepseek-chat", "deepseek/deepseek-reasoner"},
	"kgw":          {"kilo-auto/free", "nvidia/nemotron-3-super-120b-a12b:free", "nvidia/nemotron-3-ultra-550b-a55b:free", "kwaipilot/kat-coder-pro-v2.5:free", "kilo-auto/frontier", "kilo-auto/balanced"},
	"kilo-gateway": {"kilo-auto/free", "nvidia/nemotron-3-super-120b-a12b:free", "nvidia/nemotron-3-ultra-550b-a55b:free", "kwaipilot/kat-coder-pro-v2.5:free", "kilo-auto/frontier", "kilo-auto/balanced"},
	"kilocode":     {"anthropic/claude-sonnet-4-20250514", "anthropic/claude-opus-4-20250514", "google/gemini-2.5-pro", "google/gemini-2.5-flash", "openai/gpt-4.1", "openai/o3", "deepseek/deepseek-chat", "deepseek/deepseek-reasoner"},
	"kimchi":       {"minimax-m3", "kimi-k2.7", "kimi-k2.6", "kimi-k2.5", "nemotron-3-ultra-fp4", "minimax-m2.7", "claude-opus-4-6", "claude-sonnet-4-6"},
	"kimi":         {"kimi-k3", "k3", "kimi-for-coding", "kimi-for-coding-highspeed", "kimi-k2.7-code", "kimi-k2.7-code-highspeed", "kimi-k2.6", "kimi-k2.5", "kimi-k2.5-thinking", "kimi-latest"},
	"kiro":         {"claude-opus-5", "claude-opus-5-thinking", "claude-opus-5-agentic", "claude-opus-5-thinking-agentic", "claude-opus-4.8", "claude-opus-4.8-thinking", "claude-opus-4.8-agentic", "claude-opus-4.8-thinking-agentic", "claude-opus-4.7", "claude-opus-4.7-thinking", "claude-opus-4.7-agentic", "claude-opus-4.7-thinking-agentic", "claude-opus-4.5", "claude-opus-4.5-thinking", "claude-opus-4.5-agentic", "claude-opus-4.5-thinking-agentic", "claude-sonnet-5", "claude-sonnet-4.5", "claude-haiku-4.5", "deepseek-3.2", "qwen3-coder-next", "glm-5", "MiniMax-M2.5", "gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna", "claude-sonnet-5-thinking", "claude-sonnet-4.5-thinking", "claude-haiku-4.5-thinking", "gpt-5.6-sol-thinking", "gpt-5.6-terra-thinking", "gpt-5.6-luna-thinking", "claude-sonnet-5-agentic", "claude-sonnet-4.5-agentic", "claude-haiku-4.5-agentic", "gpt-5.6-sol-agentic", "gpt-5.6-terra-agentic", "gpt-5.6-luna-agentic", "claude-sonnet-5-thinking-agentic", "claude-sonnet-4.5-thinking-agentic", "claude-haiku-4.5-thinking-agentic", "gpt-5.6-sol-thinking-agentic", "gpt-5.6-terra-thinking-agentic", "gpt-5.6-luna-thinking-agentic"},
	"kr":           {"claude-opus-5", "claude-opus-5-thinking", "claude-opus-5-agentic", "claude-opus-5-thinking-agentic", "claude-opus-4.8", "claude-opus-4.8-thinking", "claude-opus-4.8-agentic", "claude-opus-4.8-thinking-agentic", "claude-opus-4.7", "claude-opus-4.7-thinking", "claude-opus-4.7-agentic", "claude-opus-4.7-thinking-agentic", "claude-opus-4.5", "claude-opus-4.5-thinking", "claude-opus-4.5-agentic", "claude-opus-4.5-thinking-agentic", "claude-sonnet-5", "claude-sonnet-4.5", "claude-haiku-4.5", "deepseek-3.2", "qwen3-coder-next", "glm-5", "MiniMax-M2.5", "gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna", "claude-sonnet-5-thinking", "claude-sonnet-4.5-thinking", "claude-haiku-4.5-thinking", "gpt-5.6-sol-thinking", "gpt-5.6-terra-thinking", "gpt-5.6-luna-thinking", "claude-sonnet-5-agentic", "claude-sonnet-4.5-agentic", "claude-haiku-4.5-agentic", "gpt-5.6-sol-agentic", "gpt-5.6-terra-agentic", "gpt-5.6-luna-agentic", "claude-sonnet-5-thinking-agentic", "claude-sonnet-4.5-thinking-agentic", "claude-haiku-4.5-thinking-agentic", "gpt-5.6-sol-thinking-agentic", "gpt-5.6-terra-thinking-agentic", "gpt-5.6-luna-thinking-agentic"},
	"llm7":         {"gpt-5.5", "claude-opus-5", "deepseek-v4-flash", "grok-4.5", "kimi-k3"},
	"mimo-free":    {"mimo-auto"},
	"minimax":      {"MiniMax-M3", "MiniMax-M2.7", "MiniMax-M2.5", "MiniMax-M2.1", "minimax-image-01", "speech-2.8-hd", "speech-2.8-turbo", "speech-2.6-hd", "speech-2.6-turbo", "speech-02-hd", "speech-02-turbo", "speech-01-hd", "speech-01-turbo"},
	"minimax-cn":   {"MiniMax-M3", "MiniMax-M2.7", "MiniMax-M2.5", "MiniMax-M2.1", "speech-2.8-hd", "speech-2.8-turbo", "speech-2.6-hd", "speech-2.6-turbo", "speech-02-hd", "speech-02-turbo", "speech-01-hd", "speech-01-turbo"},
	"mistral":      {"mistral-large-latest", "codestral-latest", "mistral-medium-latest", "mistral-embed"},
	"wally":        {"glm-5.3-flash", "deepseek-v4.1-flash", "mimo-v2.6-pro"},
	"mmf":          {"mimo-auto"},
	"morph":        {"morph-v3-large", "morph-v3-fast", "morph-qwen35-397b", "morph-minimax27-230b", "morph-qwen36-27b", "morph-dsv4flash"},
	"nanobanana":   {"nanobanana-flash", "nanobanana-pro"},
	"nebius":       {"meta-llama/Llama-3.3-70B-Instruct", "Qwen/Qwen3-Embedding-8B"},
	"nace":         {"drex-max", "drex-max-v1.1", "drex-max-finance", "drex-v2.0", "drex-latest"},
	"nc":           {"drex-max", "drex-max-v1.1", "drex-max-finance", "drex-v2.0", "drex-latest"},
	"drex":         {"drex-max", "drex-max-v1.1", "drex-max-finance", "drex-v2.0", "drex-latest"},
	// Probed one by one against integrate.api.nvidia.com/v1/chat/completions
	// on 2026-11-09 (non-streaming, max_tokens:1). The old catalogue was mostly
	// dead: minimax-m2.7, minimax-m3, glm-5.2, deepseek-v4-pro and
	// deepseek-v4-flash now return 410 Gone; kimi-k2.6, nemotron-3-super,
	// nemotron-4-340b and llama-3.1-nemotron-* answer 404 "Function ... Not
	// found for account" (they need Public API Endpoints permission); and the
	// TTS/ASR ids (nv-embedqa-e5-v5, parakeet-ctc-1.1b-asr, fastpitch,
	// tacotron2) are not chat models. deepseek-v4.1-flash, glm-5.3-flash,
	// gpt-oss-20b and mistral-large-4-1t-a52b timed out from this connection
	// and were left out rather than listed on faith; minimax-m3.1-flash is slow
	// (tens of seconds) but answers. Only the five that returned content stay.
	"nvidia":               {"nvidia/nemotron-3-ultra-550b-a55b", "nvidia/nemotron-3-nano-omni-30b-a3b-reasoning", "nvidia/nemotron-3.5-lightning-30b-a3b", "nvidia/nemotron-3.5-bolt-e4b", "minimaxai/minimax-m3.1-flash"},
	"oc":                   {"muse-spark-1.2-contributor-free", "muse-spark-1.3-contributor-free"},
	"ollama":               {"gpt-oss:120b", "kimi-k2.5", "glm-5", "minimax-m2.5", "glm-4.7-flash", "qwen3.5", "minimax-m3"},
	"openai":               {"gpt-5.4", "gpt-5.4-mini", "gpt-5.4-nano", "gpt-5.2", "gpt-5.1", "gpt-5", "gpt-5-mini", "gpt-5-nano", "gpt-4o", "gpt-4o-mini", "gpt-4-turbo", "gpt-4.1", "gpt-4.1-mini", "gpt-4.1-nano", "o3", "o3-mini", "o3-pro", "o4-mini", "o1", "o1-mini", "text-embedding-3-large", "text-embedding-3-small", "text-embedding-ada-002", "tts-1", "tts-1-hd", "gpt-4o-mini-tts", "whisper-1", "gpt-4o-transcribe", "gpt-4o-mini-transcribe", "gpt-image-2.5", "gpt-image-2.5-flare", "gpt-image-2.5-sunburst", "gpt-image-1", "dall-e-3", "dall-e-2"},
	"opencode":             {"muse-spark-1.2-contributor-free", "muse-spark-1.3-contributor-free"},
	"opencode-go":          {"deepseek-flash", "glm-5.3-flash", "glm-5.3", "glm-5.2", "glm-5.1", "kimi-k2.7-code", "kimi-k2.6", "kimi-k3", "deepseek-v4-pro", "deepseek-v4-flash", "deepseek-v4-flash-vision-exp", "longcat-2.0", "mimo-v2.5", "mimo-v2.5-pro", "minimax-m3", "minimax-m2.7", "minimax-m2.5", "qwen3.8-max", "qwen3.8-flash", "qwen3.7-max", "qwen3.7-plus", "qwen3.6-plus", "hy4-preview", "hy3", "grok-4.6", "gpt-5.6-luna", "muse-spark-1.2-contributor", "muse-spark-1.3-contributor"},
	"openrouter":           {"openai/text-embedding-3-large", "openai/text-embedding-3-small", "openai/text-embedding-ada-002", "qwen/qwen3-embedding-8b", "perplexity/pplx-embed-v1-4b", "perplexity/pplx-embed-v1-0.6b", "nvidia/llama-nemotron-embed-vl-1b-v2:free", "openai/gpt-4o-mini-tts", "openai/tts-1-hd", "openai/tts-1", "openai/dall-e-3", "openai/gpt-image-1", "google/imagen-3.0-generate-002", "black-forest-labs/FLUX.1-schnell", "google/veo-3.1", "openai/sora-2-pro", "bytedance/seedance-2.0"},
	"perplexity":           {"sonar-pro", "sonar"},
	"perplexity-agent":     {"perplexity/sonar", "openai/gpt-5.5", "openai/gpt-5.4", "openai/gpt-5.4-mini", "anthropic/claude-sonnet-4-6", "anthropic/claude-opus-4-8", "google/gemini-3.1-pro-preview", "xai/grok-4.20-reasoning", "perplexity/glm-5.2", "perplexity/kimi-k2.7-code", "nvidia/nemotron-3-super-120b-a12b"},
	"perplexity-web":       {"pplx-auto", "pplx-sonar", "pplx-gpt", "pplx-gemini", "pplx-sonnet", "pplx-opus", "pplx-nemotron"},
	"playht":               {"PlayDialog", "Play3.0-mini"},
	"polly":                {"standard", "neural", "long-form", "generative"},
	"poolside":             {"poolside/laguna-s-2.1", "poolside/laguna-xs-2.1"},
	"nous":                 {"meituan/longcat-2.5-preview:free", "meituan/longcat-2.0:free", "stepfun/step-5-preview:free", "stepfun/step-3.7-flash:free", "upstage/solar-mini4:free", "poolside/laguna-s-2.1:free", "poolside/laguna-xs-2.1:free"},
	"qd":                   {"ultimate", "auto", "performance", "efficient", "lite", "qmodel_38max", "qmodel_latest", "qmodel", "qfmodel", "kmodel_latest", "kmodel", "gmodel", "gfmodel", "dmodel", "dfmodel", "mmodel"},
	"qianfan":              {"deepseek-v4-pro", "deepseek-v4-flash", "glm-5.2", "glm-5.1", "kimi-k2.6", "qwen3.5-397b-a17b", "qwen3.5-27b"},
	"qoder":                {"ultimate", "auto", "performance", "efficient", "lite", "qmodel_38max", "qmodel_latest", "qmodel", "qfmodel", "kmodel_latest", "kmodel", "gmodel", "gfmodel", "dmodel", "dfmodel", "mmodel"},
	"recraft":              {"recraftv3", "recraftv2"},
	"runwayml":             {"gen4_image", "gen4_image_turbo", "gen4_turbo", "gen3a_turbo"},
	"samba":                {"MiniMax-M2.7"},
	"sambanova":            {"MiniMax-M2.7"},
	"sdwebui":              {"stable-diffusion-v1-5", "sdxl-base-1.0"},
	"selfhosted-embedding": {"embedding"},
	"selfhosted-stt":       {"whisper-1"},
	"selfhosted-tts":       {"kokoro"},
	"siliconflow":          {"deepseek-ai/DeepSeek-V4-Pro", "deepseek-ai/DeepSeek-V4-Flash", "deepseek-ai/DeepSeek-V3.2", "deepseek-ai/DeepSeek-V3.2-Exp", "deepseek-ai/DeepSeek-V3.1", "deepseek-ai/DeepSeek-V3.1-Terminus", "deepseek-ai/DeepSeek-R1", "Qwen/Qwen3.5-397B-A17B", "Qwen/Qwen3.5-122B-A10B", "zai-org/GLM-5.1", "zai-org/GLM-5", "moonshotai/Kimi-K2.6", "moonshotai/Kimi-K2.5", "openai/gpt-oss-120b", "MiniMaxAI/MiniMax-M2.5", "inclusionAI/Ling-flash-2.0"},
	"stability-ai":         {"stable-image-ultra", "stable-image-core", "sd3.5-large", "sd3.5-large-turbo", "sd3.5-medium"},
	"tencent":              {"hunyuan-turbos-latest", "hunyuan-t1-latest"},
	"together":             {"meta-llama/Llama-3.3-70B-Instruct-Turbo", "deepseek-ai/DeepSeek-R1", "Qwen/Qwen3-235B-A22B", "meta-llama/Llama-4-Maverick-17B-128E-Instruct-FP8", "BAAI/bge-large-en-v1.5", "togethercomputer/m2-bert-80M-8k-retrieval"},
	"tokenrouter":          {"anthropic/claude-haiku-4.5", "anthropic/claude-sonnet-4.6", "anthropic/claude-opus-4.8", "anthropic/claude-opus-4.8-fast", "openai/gpt-5.4", "openai/gpt-5.4-mini", "openai/gpt-5.4-pro", "openai/gpt-5.5", "openai/gpt-5.6-sol", "google/gemini-3.5-flash", "google/gemini-3.6-flash", "deepseek/deepseek-v4-flash", "deepseek/deepseek-v4-pro", "qwen/qwen3-coder-next", "qwen/qwen3.7-max", "qwen/qwen3.8-max", "moonshotai/kimi-k2.7-code", "moonshotai/kimi-k3-free", "z-ai/glm-5.3-free", "z-ai/glm-5.2", "z-ai/glm-5-turbo", "x-ai/grok-4.5"},
	"tortoise":             {"tortoise-v2"},
	"tr":                   {"auto", "work", "gemini-3.1-pro", "gemini-3-flash-solo", "minimax-m3", "minimax-m2.7", "kimi-k2.5", "gpt-5.4", "gpt-5.2"},
	"trae":                 {"auto", "work", "gemini-3.1-pro", "gemini-3-flash-solo", "minimax-m3", "minimax-m2.7", "kimi-k2.5", "gpt-5.4", "gpt-5.2"},
	// TwinMind models verified against /api/v3/chat/models. "auto" is the free
	// default; the pro-tier models answer with their own weights (verified live).
	// max-tier models are listed last: TwinMind accepts them without error but
	// streams nothing for a non-max account, so an operator picking one gets an
	// empty completion rather than a failure to route on.
	"twinmind": {"auto", "claude-sonnet-4-6", "claude-sonnet-5", "gemini-3.7-flash", "gemini-3.6-flash", "gpt-5.6-terra", "gpt-6-luna", "claude-opus-5-5-thinking", "claude-opus-5-thinking", "gemini-3.8-flash-thinking", "gemini-3.1-pro-thinking", "gpt-6-astra-thinking", "gpt-6-sol-thinking"},
	// Perch free Starter tier. These are the ids the current perchai-cli
	// (2.4.150) shows; each maps to a different manualModelOptionId (see
	// executor.PerchModelOption), because the backend id is not the display id.
	"perch":            {"deepseek-flash-starter", "ernie-5.5-flash-starter", "glm-5.3-flash-starter"},
	"pch":              {"deepseek-flash-starter", "ernie-5.5-flash-starter", "glm-5.3-flash-starter"},
	"venice":           {"venice-uncensored-1-2", "zai-org-glm-5", "qwen3-235b-a22b-instruct-2507", "qwen3-coder-480b-a35b-instruct-turbo", "qwen3-vl-235b-a22b", "deepseek-v4-pro", "llama-3.3-70b", "hermes-3-llama-3.1-405b", "mistral-small-3-2-24b-instruct", "text-embedding-3-large", "text-embedding-bge-m3", "text-embedding-qwen3-8b", "venice-sd35", "flux-2-pro", "gpt-image-2"},
	"vertex":           {"gemini-3.1-pro-preview", "gemini-3.1-flash-lite-preview", "gemini-3-flash-preview", "gemini-2.5-flash", "veo-3.1-generate-preview", "veo-3.1-fast-generate-preview", "veo-3.0-generate-001", "veo-2.0-generate-001"},
	"vertex-partner":   {"deepseek-ai/deepseek-v3.2-maas", "qwen/qwen3-next-80b-a3b-thinking-maas", "qwen/qwen3-next-80b-a3b-instruct-maas", "zai-org/glm-5-maas"},
	"volcengine-ark":   {"Doubao-Seed-2.0-Code", "Doubao-Seed-2.0-pro", "Doubao-Seed-2.0-lite", "Doubao-Seed-Code", "DeepSeek-V4-Flash", "DeepSeek-V4-Pro", "GLM-5.1", "MiniMax-M2.7", "Kimi-K2.6"},
	"voyage-ai":        {"voyage-3-large", "voyage-3.5", "voyage-3.5-lite", "voyage-code-3", "voyage-finance-2", "voyage-law-2", "voyage-multilingual-2"},
	"windsurf":         {"swe-1.6-fast", "swe-1.6", "swe-1.5-fast", "swe-1.5", "claude-opus-4.7-max", "claude-opus-4.7-xhigh", "claude-opus-4.7-high", "claude-opus-4.7-medium", "claude-opus-4.7-low", "claude-opus-4.7-review", "claude-sonnet-4.6-thinking-1m", "claude-sonnet-4.6-1m", "claude-sonnet-4.6-thinking", "claude-sonnet-4.6", "claude-opus-4.6-thinking", "claude-opus-4.6", "claude-opus-4.5-thinking", "claude-opus-4.5", "claude-sonnet-4.5-thinking", "claude-sonnet-4.5", "claude-haiku-4.5", "gpt-5.5-xhigh-fast", "gpt-5.5-xhigh", "gpt-5.5-high-fast", "gpt-5.5-high", "gpt-5.5-medium-fast", "gpt-5.5-medium", "gpt-5.5-low-fast", "gpt-5.5-low", "gpt-5.5-none-fast", "gpt-5.5-none", "gpt-5.4-xhigh-fast", "gpt-5.4-xhigh", "gpt-5.4-high-fast", "gpt-5.4-high", "gpt-5.4-medium-fast", "gpt-5.4-medium", "gpt-5.4-low-fast", "gpt-5.4-low", "gpt-5.4-none-fast", "gpt-5.4-none", "gpt-5.4-mini-xhigh", "gpt-5.4-mini-high", "gpt-5.4-mini-medium", "gpt-5.4-mini-low", "gpt-5.3-codex-xhigh-fast", "gpt-5.3-codex-xhigh", "gpt-5.3-codex-high-fast", "gpt-5.3-codex-high", "gpt-5.3-codex-medium-fast", "gpt-5.3-codex-medium", "gpt-5.3-codex-low-fast", "gpt-5.3-codex-low", "gpt-5.2-xhigh", "gpt-5.2-high", "gpt-5.2-medium", "gpt-5.2-low", "gpt-5.2-none", "gpt-5", "gpt-4.1", "gpt-4.1-mini", "gpt-4.1-nano", "gpt-4o", "gpt-4o-mini", "gemini-3.1-pro-high", "gemini-3.1-pro-low", "gemini-3.0-flash-high", "gemini-3.0-flash-medium", "gemini-3.0-flash-low", "gemini-3.0-flash-minimal", "gemini-2.5-pro", "deepseek-v4", "kimi-k2.6", "kimi-k2.5", "glm-5.1"},
	"ws":               {"swe-1.6-fast", "swe-1.6", "swe-1.5-fast", "swe-1.5", "claude-opus-4.7-max", "claude-opus-4.7-xhigh", "claude-opus-4.7-high", "claude-opus-4.7-medium", "claude-opus-4.7-low", "claude-opus-4.7-review", "claude-sonnet-4.6-thinking-1m", "claude-sonnet-4.6-1m", "claude-sonnet-4.6-thinking", "claude-sonnet-4.6", "claude-opus-4.6-thinking", "claude-opus-4.6", "claude-opus-4.5-thinking", "claude-opus-4.5", "claude-sonnet-4.5-thinking", "claude-sonnet-4.5", "claude-haiku-4.5", "gpt-5.5-xhigh-fast", "gpt-5.5-xhigh", "gpt-5.5-high-fast", "gpt-5.5-high", "gpt-5.5-medium-fast", "gpt-5.5-medium", "gpt-5.5-low-fast", "gpt-5.5-low", "gpt-5.5-none-fast", "gpt-5.5-none", "gpt-5.4-xhigh-fast", "gpt-5.4-xhigh", "gpt-5.4-high-fast", "gpt-5.4-high", "gpt-5.4-medium-fast", "gpt-5.4-medium", "gpt-5.4-low-fast", "gpt-5.4-low", "gpt-5.4-none-fast", "gpt-5.4-none", "gpt-5.4-mini-xhigh", "gpt-5.4-mini-high", "gpt-5.4-mini-medium", "gpt-5.4-mini-low", "gpt-5.3-codex-xhigh-fast", "gpt-5.3-codex-xhigh", "gpt-5.3-codex-high-fast", "gpt-5.3-codex-high", "gpt-5.3-codex-medium-fast", "gpt-5.3-codex-medium", "gpt-5.3-codex-low-fast", "gpt-5.3-codex-low", "gpt-5.2-xhigh", "gpt-5.2-high", "gpt-5.2-medium", "gpt-5.2-low", "gpt-5.2-none", "gpt-5", "gpt-4.1", "gpt-4.1-mini", "gpt-4.1-nano", "gpt-4o", "gpt-4o-mini", "gemini-3.1-pro-high", "gemini-3.1-pro-low", "gemini-3.0-flash-high", "gemini-3.0-flash-medium", "gemini-3.0-flash-low", "gemini-3.0-flash-minimal", "gemini-2.5-pro", "deepseek-v4", "kimi-k2.6", "kimi-k2.5", "glm-5.1"},
	"xai":              {"grok-4.6", "grok-4.5", "grok-4", "grok-4-fast-reasoning", "grok-code-fast-1", "grok-3", "grok-2-image-1212", "grok-imagine-video"},
	"xiaomi-mimo":      {"mimo-x-pro-preview", "mimo-x-flash-preview", "mimo-v2.5-pro", "mimo-v2.5", "mimo-v2-omni", "mimo-v2-flash", "mimo-v2.5-tts"},
	"xiaomi-tokenplan": {"mimo-v2.5-pro", "mimo-v2.5-pro-claude", "mimo-v2.5", "mimo-v2-pro", "mimo-v2-omni", "mimo-v2-tts", "mimo-v2.5-tts", "mimo-v2.5-tts-voiceclone", "mimo-v2.5-tts-voicedesign"},
}

// GetProviderModels returns the list of models for a provider or alias.
func GetProviderModels(aliasOrID string) []string {
	if models, ok := ProviderModels[aliasOrID]; ok {
		return models
	}
	if canon, ok := ProviderAliasMap[aliasOrID]; ok {
		if models, ok := ProviderModels[canon]; ok {
			return models
		}
	}
	return nil
}
