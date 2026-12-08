package executor

import (
	"encoding/json/v2"
	"testing"
)

// TestCodebuddyAggregatorKeepsUsageOnlyChunk pins that a streamed turn keeps the
// cache figures: the upstream reports usage on a final chunk whose choices array
// is empty, and reading it after the "no choices" guard dropped it.
func TestCodebuddyAggregatorKeepsUsageOnlyChunk(t *testing.T) {
	raw := []byte("data: {\"id\":\"c1\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"},\"finish_reason\":null}]}\n\n" +
		"data: {\"id\":\"c1\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n" +
		"data: {\"id\":\"c1\",\"model\":\"m\",\"choices\":[],\"usage\":{\"prompt_tokens\":900,\"completion_tokens\":4,\"prompt_tokens_details\":{\"cached_tokens\":768}}}\n\n" +
		"data: [DONE]\n\n")

	out, ok := sseToOpenAIJSON(raw)
	if !ok {
		t.Fatal("aggregation failed")
	}
	var got struct {
		Usage struct {
			PromptTokens int `json:"prompt_tokens"`
			Details      struct {
				Cached int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Usage.PromptTokens != 900 || got.Usage.Details.Cached != 768 {
		t.Errorf("usage lost: %+v", got.Usage)
	}
}
