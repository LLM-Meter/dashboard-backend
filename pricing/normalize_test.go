package pricing

import (
	"encoding/json"
	"errors"
	"testing"
)

func mustParse(t *testing.T, s string) map[string]json.RawMessage {
	t.Helper()
	u, err := ParseUsage(json.RawMessage(s))
	if err != nil {
		t.Fatalf("ParseUsage(%s): %v", s, err)
	}
	return u
}

func TestNormalize(t *testing.T) {
	tests := []struct {
		name    string
		format  string
		usage   string
		want    NormalizedUsage
		wantErr string
	}{
		{
			name:   "N1 openai_chat with cache and reasoning",
			format: FormatOpenAIChat,
			usage: `{"prompt_tokens": 10000, "completion_tokens": 500, "total_tokens": 10500,
				"prompt_tokens_details": {"cached_tokens": 8000, "audio_tokens": 0},
				"completion_tokens_details": {"reasoning_tokens": 120, "audio_tokens": 0}}`,
			want: NormalizedUsage{InputTokens: 2000, CachedInputTokens: 8000, OutputTokens: 500, ReasoningTokens: 120},
		},
		{
			name:    "N2 openai_chat cached exceeds prompt",
			format:  FormatOpenAIChat,
			usage:   `{"prompt_tokens": 100, "prompt_tokens_details": {"cached_tokens": 200}}`,
			wantErr: "cached tokens exceed prompt tokens",
		},
		{
			name:   "N3 openai_responses",
			format: FormatOpenAIResponses,
			usage: `{"input_tokens": 10000, "input_tokens_details": {"cached_tokens": 8000},
				"output_tokens": 500, "total_tokens": 10500}`,
			want: NormalizedUsage{InputTokens: 2000, CachedInputTokens: 8000, OutputTokens: 500},
		},
		{
			name:   "N4 anthropic without TTL breakdown",
			format: FormatAnthropic,
			usage: `{"input_tokens": 1200, "cache_creation_input_tokens": 2000,
				"cache_read_input_tokens": 8000, "output_tokens": 450}`,
			want: NormalizedUsage{InputTokens: 1200, CachedInputTokens: 8000, CacheWriteTokens: 2000, OutputTokens: 450},
		},
		{
			name:   "N5 anthropic with TTL breakdown",
			format: FormatAnthropic,
			usage: `{"input_tokens": 1200, "cache_creation_input_tokens": 2000,
				"cache_read_input_tokens": 8000, "output_tokens": 450,
				"cache_creation": {"ephemeral_5m_input_tokens": 1500, "ephemeral_1h_input_tokens": 500},
				"service_tier": "standard"}`,
			want: NormalizedUsage{InputTokens: 1200, CachedInputTokens: 8000, CacheWriteTokens: 1500, CacheWrite1hTokens: 500, OutputTokens: 450},
		},
		{
			name:   "anthropic empty cache_creation falls back to total",
			format: FormatAnthropic,
			usage:  `{"input_tokens": 10, "cache_creation_input_tokens": 2000, "cache_creation": {}, "output_tokens": 1}`,
			want:   NormalizedUsage{InputTokens: 10, CacheWriteTokens: 2000, OutputTokens: 1},
		},
		{
			name:   "anthropic empty cache_creation falls back to total",
			format: FormatAnthropic,
			usage:  `{"input_tokens": 10, "cache_creation_input_tokens": 2000, "cache_creation": {}, "output_tokens": 1}`,
			want:   NormalizedUsage{InputTokens: 10, CacheWriteTokens: 2000, OutputTokens: 1},
		},
		{
			name:   "N6 gemini",
			format: FormatGemini,
			usage: `{"promptTokenCount": 5000, "cachedContentTokenCount": 4000, "candidatesTokenCount": 300,
				"thoughtsTokenCount": 200, "toolUsePromptTokenCount": 0, "totalTokenCount": 5500}`,
			want: NormalizedUsage{InputTokens: 1000, CachedInputTokens: 4000, OutputTokens: 500, ReasoningTokens: 200},
		},
		{
			name:   "N7 normalized",
			format: FormatNormalized,
			usage:  `{"input_tokens": 1000, "output_tokens": 200}`,
			want:   NormalizedUsage{InputTokens: 1000, OutputTokens: 200},
		},
		{
			name:    "N8 negative completion tokens",
			format:  FormatOpenAIChat,
			usage:   `{"prompt_tokens": 10, "completion_tokens": -5}`,
			wantErr: "usage.completion_tokens must be a non-negative integer",
		},
		{
			name:    "fractional token count",
			format:  FormatNormalized,
			usage:   `{"input_tokens": 1.5}`,
			wantErr: "usage.input_tokens must be a non-negative integer",
		},
		{
			name:    "string token count",
			format:  FormatNormalized,
			usage:   `{"input_tokens": "10"}`,
			wantErr: "usage.input_tokens must be a non-negative integer",
		},
		{
			name:    "nested detail value invalid",
			format:  FormatOpenAIChat,
			usage:   `{"prompt_tokens": 10, "prompt_tokens_details": {"cached_tokens": -1}}`,
			wantErr: "usage.prompt_tokens_details.cached_tokens must be a non-negative integer",
		},
		{
			name:   "embedding with zero output",
			format: FormatOpenAIChat,
			usage:  `{"prompt_tokens": 8, "total_tokens": 8}`,
			want:   NormalizedUsage{InputTokens: 8},
		},
		{
			name:   "unknown keys ignored, nulls are zero",
			format: FormatNormalized,
			usage:  `{"input_tokens": 3, "output_tokens": null, "foo": "bar"}`,
			want:   NormalizedUsage{InputTokens: 3},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Normalize(tt.format, mustParse(t, tt.usage))
			if tt.wantErr != "" {
				var ue *UsageError
				if !errors.As(err, &ue) {
					t.Fatalf("want UsageError %q, got %v", tt.wantErr, err)
				}
				if ue.Message != tt.wantErr {
					t.Fatalf("want error %q, got %q", tt.wantErr, ue.Message)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestDetectFormat(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		usage    string
		want     string
	}{
		{"N9 openai chat", "openai", `{"prompt_tokens": 1}`, FormatOpenAIChat},
		{"N9 openai responses", "openai", `{"input_tokens": 1}`, FormatOpenAIResponses},
		{"N9 anthropic", "anthropic", `{"input_tokens": 1}`, FormatAnthropic},
		{"N9 unknown provider", "mistral", `{"input_tokens": 1}`, FormatNormalized},
		{"google provider", "google", `{"promptTokenCount": 1}`, FormatGemini},
		{"gemini keys on other provider", "vertex", `{"promptTokenCount": 1}`, FormatGemini},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DetectFormat(tt.provider, mustParse(t, tt.usage)); got != tt.want {
				t.Fatalf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestParseUsageRejectsNonObjects(t *testing.T) {
	for _, s := range []string{``, `null`, `[]`, `5`, `"x"`} {
		if _, err := ParseUsage(json.RawMessage(s)); err == nil {
			t.Errorf("ParseUsage(%q): expected error", s)
		}
	}
}
