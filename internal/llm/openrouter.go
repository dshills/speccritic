package llm

import (
	"context"
	"strings"
)

// openrouterAPIURL is a var to allow test overrides via httptest.
var openrouterAPIURL = "https://openrouter.ai/api/v1/chat/completions"

// OpenRouterAPIURL returns the current OpenRouter API endpoint URL.
// Exposed for use by integration tests via httptest servers.
func OpenRouterAPIURL() string { return openrouterAPIURL }

// SetOpenRouterAPIURL overrides the OpenRouter API endpoint URL.
// Intended for use in tests only.
func SetOpenRouterAPIURL(u string) { openrouterAPIURL = u }

// openrouterProvider reaches many vendors' models through OpenRouter's
// OpenAI-compatible API. Model ids name the vendor, as in
// "openai/gpt-6.1-sol" or "anthropic/claude-opus-5.5".
type openrouterProvider struct {
	model  string
	apiKey string // unexported; never serialized by encoding/json
	state  chatState
}

func (p *openrouterProvider) Complete(ctx context.Context, req *Request) (*Response, error) {
	endpoint := chatEndpoint{
		name:   "openrouter",
		url:    openrouterAPIURL,
		apiKey: p.apiKey,
		// OpenRouter takes max_completion_tokens for every model and maps it
		// to what the upstream provider expects.
		completionTokens: func(string) bool { return true },
		// OpenRouter uses prompt_cache_key to keep requests on the provider
		// that already holds their prefix in cache.
		cacheKey: true,
		// OpenRouter may route a request to a provider that ignores
		// response_format, so the model is also shown the shape.
		describeSchema:  true,
		cacheBreakpoint: openrouterNeedsBreakpoint,
	}
	return completeChat(ctx, endpoint, &p.state, p.model, req)
}

// openrouterNeedsBreakpoint reports whether model caches only up to an
// explicit cache_control breakpoint. Anthropic models do; OpenAI, Gemini and
// most others cache a repeated prefix on their own.
func openrouterNeedsBreakpoint(model string) bool {
	model = strings.ToLower(strings.TrimPrefix(model, "~"))
	return strings.HasPrefix(model, "anthropic/")
}
