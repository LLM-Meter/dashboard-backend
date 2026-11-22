package pricing

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
)

const (
	FormatOpenAIChat      = "openai_chat"
	FormatOpenAIResponses = "openai_responses"
	FormatAnthropic       = "anthropic"
	FormatGemini          = "gemini"
	FormatNormalized      = "normalized"
)

// NormalizedUsage is the provider-independent billing breakdown of one request.
type NormalizedUsage struct {
	InputTokens        int64 // uncached input, full price
	CachedInputTokens  int64 // cache reads
	CacheWriteTokens   int64 // cache writes, 5m / unknown TTL
	CacheWrite1hTokens int64 // cache writes, 1h TTL
	OutputTokens       int64 // includes reasoning
	ReasoningTokens    int64 // informational
}

// UsageError is a validation error on the request's `usage` field.
type UsageError struct {
	Message string
}

func (e *UsageError) Error() string {
	return e.Message
}

func usageErrorf(format string, args ...any) error {
	return &UsageError{Message: fmt.Sprintf(format, args...)}
}

const errCachedExceedsPrompt = "cached tokens exceed prompt tokens"

type normalizer func(usage map[string]json.RawMessage) (NormalizedUsage, error)

// normalizers is the single list of supported usage formats.
var normalizers = map[string]normalizer{
	FormatOpenAIChat: func(usage map[string]json.RawMessage) (NormalizedUsage, error) {
		return normalizeOpenAI(usage, "prompt_tokens", "prompt_tokens_details", "completion_tokens", "completion_tokens_details")
	},
	FormatOpenAIResponses: func(usage map[string]json.RawMessage) (NormalizedUsage, error) {
		return normalizeOpenAI(usage, "input_tokens", "input_tokens_details", "output_tokens", "output_tokens_details")
	},
	FormatAnthropic:  normalizeAnthropic,
	FormatGemini:     normalizeGemini,
	FormatNormalized: normalizeNormalized,
}

func IsValidFormat(format string) bool {
	_, ok := normalizers[format]
	return ok
}

// ParseUsage decodes the raw `usage` value, which must be a JSON object.
func ParseUsage(raw json.RawMessage) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, usageErrorf("usage is required")
	}
	if trimmed[0] != '{' {
		return nil, usageErrorf("usage must be a JSON object")
	}
	var usage map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &usage); err != nil {
		return nil, usageErrorf("usage must be a JSON object")
	}
	return usage, nil
}

// DetectFormat picks the usage format when the client did not send one.
// provider must already be lower-cased.
func DetectFormat(provider string, usage map[string]json.RawMessage) string {
	_, hasPromptTokens := usage["prompt_tokens"]
	_, hasInputTokens := usage["input_tokens"]
	_, hasPromptTokenCount := usage["promptTokenCount"]

	switch {
	case provider == "openai" && hasPromptTokens:
		return FormatOpenAIChat
	case provider == "openai" && hasInputTokens:
		return FormatOpenAIResponses
	case provider == "anthropic":
		return FormatAnthropic
	case provider == "google" || hasPromptTokenCount:
		return FormatGemini
	default:
		return FormatNormalized
	}
}

// Normalize converts a provider usage object into billing buckets.
// All returned errors are *UsageError.
func Normalize(format string, usage map[string]json.RawMessage) (NormalizedUsage, error) {
	normalize, ok := normalizers[format]
	if !ok {
		return NormalizedUsage{}, usageErrorf("unsupported usage_format %q", format)
	}
	return normalize(usage)
}

func normalizeOpenAI(usage map[string]json.RawMessage, inKey, inDetailsKey, outKey, outDetailsKey string) (NormalizedUsage, error) {
	var u NormalizedUsage
	f := fieldReader{obj: usage}

	prompt := f.int(inKey)
	inDetails := f.object(inDetailsKey)
	cached := f.sub(inDetails, inDetailsKey).int("cached_tokens")
	u.OutputTokens = f.int(outKey)
	outDetails := f.object(outDetailsKey)
	u.ReasoningTokens = f.sub(outDetails, outDetailsKey).int("reasoning_tokens")
	if f.err != nil {
		return NormalizedUsage{}, f.err
	}

	u.CachedInputTokens = cached
	u.InputTokens = prompt - cached
	if u.InputTokens < 0 {
		return NormalizedUsage{}, usageErrorf(errCachedExceedsPrompt)
	}
	return u, nil
}

func normalizeAnthropic(usage map[string]json.RawMessage) (NormalizedUsage, error) {
	var u NormalizedUsage
	f := fieldReader{obj: usage}

	u.InputTokens = f.int("input_tokens")
	u.CachedInputTokens = f.int("cache_read_input_tokens")
	u.OutputTokens = f.int("output_tokens")
	cacheCreationTotal := f.int("cache_creation_input_tokens")
	breakdown := f.object("cache_creation")
	_, has5m := breakdown["ephemeral_5m_input_tokens"]
	_, has1h := breakdown["ephemeral_1h_input_tokens"]
	if has5m || has1h {
		b := f.sub(breakdown, "cache_creation")
		u.CacheWriteTokens = b.int("ephemeral_5m_input_tokens")
		u.CacheWrite1hTokens = b.int("ephemeral_1h_input_tokens")
	} else {
		u.CacheWriteTokens = cacheCreationTotal
	}
	if f.err != nil {
		return NormalizedUsage{}, f.err
	}
	return u, nil
}

func normalizeGemini(usage map[string]json.RawMessage) (NormalizedUsage, error) {
	var u NormalizedUsage
	f := fieldReader{obj: usage}

	prompt := f.int("promptTokenCount")
	toolUsePrompt := f.int("toolUsePromptTokenCount")
	cached := f.int("cachedContentTokenCount")
	candidates := f.int("candidatesTokenCount")
	thoughts := f.int("thoughtsTokenCount")
	if f.err != nil {
		return NormalizedUsage{}, f.err
	}

	u.CachedInputTokens = cached
	u.InputTokens = prompt + toolUsePrompt - cached
	if u.InputTokens < 0 {
		return NormalizedUsage{}, usageErrorf(errCachedExceedsPrompt)
	}
	u.OutputTokens = candidates + thoughts
	u.ReasoningTokens = thoughts
	return u, nil
}

func normalizeNormalized(usage map[string]json.RawMessage) (NormalizedUsage, error) {
	f := fieldReader{obj: usage}
	u := NormalizedUsage{
		InputTokens:        f.int("input_tokens"),
		CachedInputTokens:  f.int("cached_input_tokens"),
		CacheWriteTokens:   f.int("cache_write_tokens"),
		CacheWrite1hTokens: f.int("cache_write_1h_tokens"),
		OutputTokens:       f.int("output_tokens"),
		ReasoningTokens:    f.int("reasoning_tokens"),
	}
	if f.err != nil {
		return NormalizedUsage{}, f.err
	}
	return u, nil
}

// fieldReader reads token counts from a JSON object, keeping the first error.
type fieldReader struct {
	obj    map[string]json.RawMessage
	prefix string
	err    error
	parent *fieldReader
}

func (f *fieldReader) setErr(err error) {
	root := f
	for root.parent != nil {
		root = root.parent
	}
	if root.err == nil {
		root.err = err
	}
}

func (f *fieldReader) path(key string) string {
	if f.prefix == "" {
		return "usage." + key
	}
	return "usage." + f.prefix + "." + key
}

// int returns the value at key; missing or null keys are 0.
func (f *fieldReader) int(key string) int64 {
	raw, ok := f.obj[key]
	if !ok {
		return 0
	}
	raw = bytes.TrimSpace(raw)
	if bytes.Equal(raw, []byte("null")) {
		return 0
	}
	n, ok := parseNonNegativeInt(raw)
	if !ok {
		f.setErr(usageErrorf("%s must be a non-negative integer", f.path(key)))
		return 0
	}
	return n
}

// object returns the nested object at key, or nil when missing or null.
func (f *fieldReader) object(key string) map[string]json.RawMessage {
	raw, ok := f.obj[key]
	if !ok {
		return nil
	}
	raw = bytes.TrimSpace(raw)
	if bytes.Equal(raw, []byte("null")) {
		return nil
	}
	var obj map[string]json.RawMessage
	if len(raw) == 0 || raw[0] != '{' || json.Unmarshal(raw, &obj) != nil {
		f.setErr(usageErrorf("%s must be an object", f.path(key)))
		return nil
	}
	return obj
}

func (f *fieldReader) sub(obj map[string]json.RawMessage, key string) *fieldReader {
	return &fieldReader{obj: obj, prefix: key, parent: f}
}

// parseNonNegativeInt accepts JSON numbers that are whole and >= 0 (e.g. 12, 12.0, 1.2e1).
func parseNonNegativeInt(raw []byte) (int64, bool) {
	if len(raw) == 0 || raw[0] == '"' {
		return 0, false
	}
	s := string(raw)
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, n >= 0
	}
	fl, err := strconv.ParseFloat(s, 64)
	if err != nil || fl < 0 || fl != math.Trunc(fl) || fl > math.MaxInt64 {
		return 0, false
	}
	return int64(fl), true
}
