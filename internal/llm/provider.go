package llm

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

// sharedHTTPClient is used by all providers. The 10-minute timeout leaves room
// for a non-streaming response that uses the whole DefaultMaxTokens budget.
var sharedHTTPClient = &http.Client{
	Timeout: 10 * time.Minute,
}

// DefaultMaxTokens is the response cap used when a caller does not set one.
// The cap costs nothing unless a response needs it, and a cap that is too low
// truncates the review mid-document.
const DefaultMaxTokens = 16384

const (
	// DefaultProvider and DefaultModel are used when model configuration is omitted.
	DefaultProvider = "anthropic"
	DefaultModel    = "claude-opus-5-5"

	defaultOpenAIModel     = "gpt-6.1-sol"
	defaultGeminiModel     = "gemini-3.8-flash"
	defaultOpenRouterModel = "openai/gpt-6.1-sol"
)

// Request holds the parameters for an LLM completion call.
//
// UserPromptCachedPrefix is an optional stable prefix prepended to the user
// message. When set, the Anthropic provider attaches a cache_control
// breakpoint to it, as does OpenRouter for Anthropic models; OpenAI, Gemini
// and other OpenRouter models benefit via automatic prefix caching as long as
// the bytes are stable across calls.
type Request struct {
	SystemPrompt           string
	UserPromptCachedPrefix string
	UserPrompt             string
	MaxTokens              int
	// Model overrides the provider's configured model when non-empty.
	Model string
	// LongCache asks a provider with explicit prompt caching to keep the
	// cached prefix for an hour instead of a few minutes. Writing it costs
	// more, so it pays only when the same prefix is likely to be sent again
	// after a pause, as when a large context file is reused across edits.
	LongCache bool
	// Schema describes the JSON the response must conform to. Nil leaves the
	// output unconstrained and undescribed.
	Schema *OutputSchema
	// Effort asks the model for more or less reasoning. Empty leaves the
	// provider's default in place. The value is passed through unchanged:
	// which levels exist depends on the provider and the model.
	Effort string
	// Attempt says why this request is being made. It is used for usage
	// reporting only and is never sent to the provider.
	Attempt Attempt
}

// Attempt distinguishes a first request from the follow-up requests made to
// fix or finish its response.
type Attempt string

const (
	// AttemptFirst is the original request.
	AttemptFirst Attempt = ""
	// AttemptRepair regenerates a response that held nothing usable.
	AttemptRepair Attempt = "repair"
	// AttemptContinuation asks for the rest of a response that was cut off.
	AttemptContinuation Attempt = "continuation"
)

// Usage is the token accounting for one completion call. Providers report
// cached input differently; these fields are normalized so the three input
// counts never overlap.
type Usage struct {
	// InputTokens counts prompt tokens billed at the full rate: those neither
	// read from nor written to the provider's prompt cache.
	InputTokens int
	// OutputTokens counts generated tokens, including any reasoning tokens
	// the provider bills as output.
	OutputTokens int
	// CacheReadTokens counts prompt tokens served from the prompt cache.
	CacheReadTokens int
	// CacheWriteTokens counts prompt tokens written to the prompt cache.
	CacheWriteTokens int
	// CostUSD is what the provider says the call cost, in US dollars. Only
	// OpenRouter reports it; it is zero for the others.
	CostUSD float64
}

// effortLevels are the reasoning effort names any supported provider accepts.
// No provider accepts all of them, and which ones a model takes changes with
// each release, so a level is passed through as given and the provider has the
// last word.
var effortLevels = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// EffortLevels returns the values Request.Effort may take, weakest first.
func EffortLevels() []string { return slices.Clone(effortLevels) }

// IsValidEffort reports whether effort is empty or a known effort level.
func IsValidEffort(effort string) bool {
	return effort == "" || slices.Contains(effortLevels, effort)
}

// Response holds the result of an LLM completion call.
type Response struct {
	Content string
	Model   string // actual model used, echoed back for meta
	// StopReason is the provider's own stop or finish reason, unmodified.
	StopReason string
	// Truncated reports that generation stopped at the output token cap, so
	// Content may end mid-document.
	Truncated bool
	// Usage is what the provider reported for this call. It is zero when the
	// provider reported nothing.
	Usage Usage
	// Retries counts requests resent after a transient failure before this
	// response arrived.
	Retries int
	// SchemaEnforced reports that the provider constrained this response to
	// the request's Schema, rather than only describing the shape in the
	// prompt.
	SchemaEnforced bool
}

// Provider is the interface for LLM completion backends.
type Provider interface {
	Complete(ctx context.Context, req *Request) (*Response, error)
}

func IsSupportedProvider(provider string) bool {
	switch strings.ToLower(provider) {
	case "anthropic", "openai", "gemini", "openrouter":
		return true
	default:
		return false
	}
}

func DefaultModelForProvider(provider string) string {
	switch strings.ToLower(provider) {
	case "openai":
		return defaultOpenAIModel
	case "gemini":
		return defaultGeminiModel
	case "openrouter":
		return defaultOpenRouterModel
	default:
		return DefaultModel
	}
}

// ProviderForModel infers the provider from a model id. An id that names a
// vendor, as in "anthropic/claude-opus-5.5", is an OpenRouter id.
func ProviderForModel(model string) string {
	model = strings.ToLower(model)
	switch {
	case strings.Contains(model, "/"):
		return "openrouter"
	case strings.HasPrefix(model, "claude"):
		return "anthropic"
	case strings.HasPrefix(model, "gpt-"), isOpenAIReasoningModel(model):
		return "openai"
	case strings.HasPrefix(model, "gemini"):
		return "gemini"
	default:
		return ""
	}
}

func isOpenAIReasoningModel(model string) bool {
	return len(model) >= 2 && model[0] == 'o' && model[1] >= '0' && model[1] <= '9'
}

// NewProvider parses a "provider:model" string and returns the appropriate Provider.
// The API key is read from the environment at construction time and validated immediately.
// Example: "anthropic:claude-opus-5-5", "openai:gpt-6.1-sol" or
// "openrouter:anthropic/claude-opus-5.5". Only the first colon separates the
// provider, so an OpenRouter variant such as ":nitro" stays in the model id.
func NewProvider(providerModel string) (Provider, error) {
	parts := strings.SplitN(providerModel, ":", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, fmt.Errorf("invalid model format %q: expected provider:model (e.g. anthropic:claude-opus-5-5)", providerModel)
	}
	provider := strings.ToLower(parts[0])
	switch provider {
	case "anthropic":
		apiKey := os.Getenv("ANTHROPIC_API_KEY")
		if apiKey == "" {
			return nil, fmt.Errorf("ANTHROPIC_API_KEY environment variable not set")
		}
		return &anthropicProvider{model: parts[1], apiKey: apiKey}, nil
	case "openai":
		apiKey := os.Getenv("OPENAI_API_KEY")
		if apiKey == "" {
			return nil, fmt.Errorf("OPENAI_API_KEY environment variable not set")
		}
		return &openaiProvider{model: parts[1], apiKey: apiKey}, nil
	case "gemini":
		apiKey := os.Getenv("GEMINI_API_KEY")
		if apiKey == "" {
			return nil, fmt.Errorf("GEMINI_API_KEY environment variable not set")
		}
		return &geminiProvider{model: parts[1], apiKey: apiKey}, nil
	case "openrouter":
		apiKey := os.Getenv("OPENROUTER_API_KEY")
		if apiKey == "" {
			return nil, fmt.Errorf("OPENROUTER_API_KEY environment variable not set")
		}
		return &openrouterProvider{model: parts[1], apiKey: apiKey}, nil
	default:
		return nil, fmt.Errorf("unknown provider %q: supported providers are anthropic, openai, gemini, openrouter", parts[0])
	}
}

// truncate limits a string to maxLen runes, appending "..." if truncated.
func truncate(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "..."
}
