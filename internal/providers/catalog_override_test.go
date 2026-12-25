package providers

import "testing"

// The free lane serves a smaller window than the paid id of the same name, and
// the name-pattern table matches on the name alone — so it advertised 1M for a
// model that accepts 330k. A client trusting that number compacted too late and
// the request died upstream after being sent.
func TestOpencodeFreeContextCap(t *testing.T) {
	clearCatalog()

	cw, _ := GetModelTokenLimitsFor("opencode", "deepseek-v4.1-flash-free")
	if cw != 200000 {
		t.Errorf("free deepseek window = %d, want 200000", cw)
	}
	cw, _ = GetModelTokenLimitsFor("opencode", "glm-5.3-flash-free")
	if cw != 200000 {
		t.Errorf("free glm window = %d, want 200000", cw)
	}

	// The paid id keeps the family window: the override is per provider+model,
	// not a blanket cap on the name.
	cw, _ = GetModelTokenLimitsFor("opencode-go", "deepseek-v4.1-flash")
	if cw != 1000000 {
		t.Errorf("paid deepseek window = %d, want 1000000", cw)
	}

	// A bare model id still resolves through the override.
	cw, _ = GetModelTokenLimitsFor("", "oc/deepseek-v4.1-flash-free")
	if cw != 200000 {
		t.Errorf("bare id window = %d, want 200000", cw)
	}

	// The dashboard reads the same numbers, not a separate table.
	cw, _ = GetDisplayTokenLimits("opencode", "deepseek-v4.1-flash-free")
	if cw != 200000 {
		t.Errorf("display window = %d, want 200000", cw)
	}
}

// The Alysis gateway refuses the chat lane at ~77.5k of its own prompt_tokens
// while /v1/models published the family's 131072. A harness that trusted that
// number packed a conversation the gateway answered 400 context_length_exceeded
// to, after the request was already sent.
func TestAlysisChatLaneContextCap(t *testing.T) {
	clearCatalog()

	cw, mo := GetModelTokenLimitsFor("alysis", "deepseek-flash")
	if cw != 76000 {
		t.Errorf("alysis deepseek-flash window = %d, want 76000", cw)
	}
	if mo != 393216 {
		t.Errorf("alysis deepseek-flash max output = %d, want 393216 (gateway ceiling)", mo)
	}
	cw, _ = GetModelTokenLimitsFor("alys", "deepseek-flash")
	if cw != 76000 {
		t.Errorf("alias window = %d, want 76000", cw)
	}

	// The /responses lane is genuinely larger: the same account served Luna at
	// 297189 input tokens, so 272000 stays and the override must not leak.
	cw, _ = GetModelTokenLimitsFor("alysis", "gpt-6-luna")
	if cw != 272000 {
		t.Errorf("luna window = %d, want 272000 (its /responses lane accepts more)", cw)
	}

	// Other providers serving the same model name keep their own window.
	cw, _ = GetModelTokenLimitsFor("river", "deepseek-ai/DeepSeek-V4.1-Flash")
	if cw != 1000000 {
		t.Errorf("river window = %d, want 1000000", cw)
	}
}

// DeepAI Code's /deepai_code/models caps almost every model at 320k context
// (and tighter on claude-haiku-5-5 and glyph-cluster). Without a provider-
// scoped override, deepseek-v4.1-flash advertised the 1M family window and
// clients compacted too late, hitting 400 context_length_exceeded upstream.
func TestDeepAIContextCaps(t *testing.T) {
	clearCatalog()

	cases := []struct {
		provider string
		model    string
		wantCW   int
		wantMO   int
	}{
		{"deepai", "deepseek-v4.1-flash", 320000, 131072},
		{"dai", "deepseek-v4.1-flash", 320000, 131072},
		{"", "dai/deepseek-v4.1-flash", 320000, 131072},
		{"deepai", "claude-haiku-5-5", 95000, 64000},
		{"deepai", "glyph-cluster", 256000, 131072},
		{"deepai", "claude-opus-5-5", 320000, 64000},
		{"deepai", "gpt-6.2-sol", 320000, 128000},
		{"deepai", "muse-ember", 1048576, 131072},
		{"deepai", "gemini-4-neon", 320000, 131072},
	}
	for _, tc := range cases {
		cw, mo := GetModelTokenLimitsFor(tc.provider, tc.model)
		if cw != tc.wantCW || mo != tc.wantMO {
			t.Errorf("GetModelTokenLimitsFor(%q, %q) = (%d, %d), want (%d, %d)",
				tc.provider, tc.model, cw, mo, tc.wantCW, tc.wantMO)
		}
	}

	if cw, mo := GetDisplayTokenLimits("deepai", "deepseek-v4.1-flash"); cw != 320000 || mo != 131072 {
		t.Errorf("GetDisplayTokenLimits(deepai, deepseek-v4.1-flash) = (%d, %d), want (320000, 131072)", cw, mo)
	}

	// DeepAI's lane cap must NOT leak onto other providers or bare model IDs.
	if cw, _ := GetModelTokenLimitsFor("opencode-go", "deepseek-v4.1-flash"); cw != 1000000 {
		t.Errorf("opencode-go deepseek-v4.1-flash window = %d, want 1000000", cw)
	}
	if cw, _ := GetModelTokenLimitsFor("", "deepseek-v4.1-flash"); cw != 1000000 {
		t.Errorf("bare deepseek-v4.1-flash window = %d, want 1000000", cw)
	}
}

// An openai-compatible node is stored under an opaque generated id, so the
// provider argument never matches a models.dev key (e.g. "subq"). GetCatalogLimits
// must fall back to the prefix embedded in the published model id ("subq/subq-savant-1.4")
// so the 4M context window from models.dev is advertised instead of 128k.
func TestOpenAICompatibleNodeCatalogPrefixLookup(t *testing.T) {
	clearCatalog()
	catalogMu.Lock()
	globalCatalog = &SyncedCatalog{
		Providers: map[string]map[string]SyncedModelLimits{
			"subq": {
				"subq-savant-1.4": {ContextWindow: 4194304, MaxOutput: 4194304},
			},
		},
	}
	catalogMu.Unlock()
	defer clearCatalog()

	nodeID := "openai-compatible-chat-47d49d6d-cb02-45fc-9eaf-f5461c5f7735"
	cw, mo := GetModelTokenLimitsFor(nodeID, "subq/subq-savant-1.4")
	if cw != 4194304 || mo != 4194304 {
		t.Errorf("GetModelTokenLimitsFor(nodeID, subq/subq-savant-1.4) = (%d, %d), want (4194304, 4194304)", cw, mo)
	}

	// Sibling subq-savant-latest absent from catalog falls back to the 4M family row.
	clearCatalog()
	cw, _ = GetModelTokenLimitsFor(nodeID, "subq/subq-savant-latest")
	if cw != 4194304 {
		t.Errorf("subq-savant-latest window = %d, want 4194304", cw)
	}
}

// Qwen4 models served through openai-compatible nodes (inferway, unrestricted-sh)
// have a 1M context window (1048576). Without a qwen4 family row before the
// generic "qwen" row, they advertised 131072/8192.
func TestQwen4FamilyContextWindow(t *testing.T) {
	clearCatalog()

	cases := []struct {
		provider string
		model    string
		wantCW   int
		wantMO   int
	}{
		{"openai-compatible-chat-inferway", "inferway/qwen/qwen4-35b-a3b-uncensored", 1048576, 65536},
		{"openai-compatible-chat-unrestricted", "unrestricted-sh/qwen4-35b-a3b-uncensored", 1048576, 65536},
		{"", "qwen4-max", 1000000, 131072},
	}
	for _, tc := range cases {
		cw, mo := GetModelTokenLimitsFor(tc.provider, tc.model)
		if cw != tc.wantCW || mo != tc.wantMO {
			t.Errorf("GetModelTokenLimitsFor(%q, %q) = (%d, %d), want (%d, %d)",
				tc.provider, tc.model, cw, mo, tc.wantCW, tc.wantMO)
		}
	}

	// Older Qwen models keep the generic 131072/8192 fallback.
	if cw, mo := GetModelTokenLimitsFor("", "qwen-2.5-72b"); cw != 131072 || mo != 8192 {
		t.Errorf("qwen-2.5-72b = (%d, %d), want (131072, 8192)", cw, mo)
	}
}
