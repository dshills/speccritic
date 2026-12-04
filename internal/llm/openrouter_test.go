package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// openrouterServer answers with the given bodies in turn (repeating the last)
// and records every request body.
func openrouterServer(t *testing.T, responses ...string) *[][]byte {
	t.Helper()
	var mu sync.Mutex
	var bodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer or-key" {
			t.Errorf("Authorization = %q", got)
		}
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, body)
		n := len(bodies)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(responses[min(n, len(responses))-1]))
	}))
	t.Cleanup(srv.Close)
	original := OpenRouterAPIURL()
	SetOpenRouterAPIURL(srv.URL)
	t.Cleanup(func() { SetOpenRouterAPIURL(original) })
	return &bodies
}

func openrouterRequest() *Request {
	return &Request{
		SystemPrompt:           "sys",
		UserPromptCachedPrefix: "<spec>shared</spec>\n",
		UserPrompt:             "\nreview\n",
		MaxTokens:              4000,
		Effort:                 "high",
		Schema:                 ReviewSchema(true, true),
	}
}

func TestOpenRouterComplete_OpenAIModel(t *testing.T) {
	bodies := openrouterServer(t, `{"model":"openai/gpt-6.1-sol","choices":[{"message":{"role":"assistant","content":"{}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1000,"completion_tokens":50,"prompt_tokens_details":{"cached_tokens":600},"cost":0.00125}}`)

	p := &openrouterProvider{model: "openai/gpt-6.1-sol", apiKey: "or-key"}
	resp, err := p.Complete(context.Background(), openrouterRequest())
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	var sent struct {
		Model               string         `json:"model"`
		Messages            []chatInput    `json:"messages"`
		MaxTokens           int            `json:"max_tokens"`
		MaxCompletionTokens int            `json:"max_completion_tokens"`
		ReasoningEffort     string         `json:"reasoning_effort"`
		PromptCacheKey      string         `json:"prompt_cache_key"`
		ResponseFormat      responseFormat `json:"response_format"`
	}
	if err := json.Unmarshal((*bodies)[0], &sent); err != nil {
		t.Fatal(err)
	}
	if sent.Model != "openai/gpt-6.1-sol" || sent.MaxCompletionTokens != 4000 || sent.MaxTokens != 0 || sent.ReasoningEffort != "high" {
		t.Errorf("request = %+v, want the model, max_completion_tokens and effort", sent)
	}
	if sent.PromptCacheKey == "" {
		t.Error("request has no prompt_cache_key for sticky routing")
	}
	if sent.ResponseFormat.Type != chatFormatJSONSchema || sent.ResponseFormat.JSONSchema == nil {
		t.Errorf("response_format = %+v, want a JSON schema", sent.ResponseFormat)
	}
	user, ok := sent.Messages[1].Content.(string)
	if !ok || !strings.HasPrefix(user, "<spec>shared</spec>\n\nreview\n") || !strings.Contains(user, `"issues"`) {
		t.Errorf("user message = %#v, want the prefix, the task and the schema example", sent.Messages[1].Content)
	}
	if resp.Model != "openrouter:openai/gpt-6.1-sol" || !resp.SchemaEnforced {
		t.Errorf("response = %+v", resp)
	}
	if resp.Usage != (Usage{InputTokens: 400, OutputTokens: 50, CacheReadTokens: 600, CostUSD: 0.00125}) {
		t.Errorf("usage = %+v", resp.Usage)
	}
}

// Anthropic models cache only up to an explicit breakpoint, so the shared
// prefix goes in its own content part that carries one.
func TestOpenRouterComplete_AnthropicModelGetsACacheBreakpoint(t *testing.T) {
	bodies := openrouterServer(t, `{"model":"anthropic/claude-opus-5.5","choices":[{"message":{"role":"assistant","content":"{}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1000,"completion_tokens":50,"prompt_tokens_details":{"cached_tokens":0,"cache_write_tokens":900}}}`)

	p := &openrouterProvider{model: "anthropic/claude-opus-5.5", apiKey: "or-key"}
	req := openrouterRequest()
	req.LongCache = true
	resp, err := p.Complete(context.Background(), req)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	var sent struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal((*bodies)[0], &sent); err != nil {
		t.Fatal(err)
	}
	var system string
	if err := json.Unmarshal(sent.Messages[0].Content, &system); err != nil || system != "sys" {
		t.Errorf("system message = %s", sent.Messages[0].Content)
	}
	var parts []chatContentPart
	if err := json.Unmarshal(sent.Messages[1].Content, &parts); err != nil {
		t.Fatalf("user content is not a list of parts: %s", sent.Messages[1].Content)
	}
	if len(parts) != 2 || parts[0].Text != "<spec>shared</spec>\n" || parts[0].CacheControl == nil ||
		parts[0].CacheControl.Type != "ephemeral" || parts[0].CacheControl.TTL != "1h" ||
		parts[1].CacheControl != nil || !strings.HasPrefix(parts[1].Text, "\nreview\n") {
		t.Errorf("user parts = %+v, want the prefix with a 1h breakpoint, then the task", parts)
	}
	if resp.Usage != (Usage{InputTokens: 100, OutputTokens: 50, CacheWriteTokens: 900}) {
		t.Errorf("usage = %+v, want cache writes counted apart from input", resp.Usage)
	}
}

// OpenRouter can accept a request and report a failure in a 200 response. A
// transient one is retried; any other is returned at once.
func TestOpenRouterComplete_FailuresInA200Response(t *testing.T) {
	fastRetries(t)
	ok := `{"model":"openai/gpt-6.1-sol","choices":[{"message":{"role":"assistant","content":"{}"},"finish_reason":"stop"}]}`

	t.Run("transient, then success", func(t *testing.T) {
		bodies := openrouterServer(t,
			`{"error":{"code":502,"message":"Provider returned error"}}`,
			`{"choices":[{"message":{"role":"assistant","content":""},"finish_reason":"error","error":{"code":503,"message":"provider overloaded"}}]}`,
			ok)
		p := &openrouterProvider{model: "openai/gpt-6.1-sol", apiKey: "or-key"}
		resp, err := p.Complete(context.Background(), openrouterRequest())
		if err != nil {
			t.Fatalf("Complete: %v", err)
		}
		if len(*bodies) != 3 || resp.Retries != 2 {
			t.Errorf("requests = %d retries = %d, want 3 and 2", len(*bodies), resp.Retries)
		}
	})

	t.Run("transient every time", func(t *testing.T) {
		bodies := openrouterServer(t, `{"error":{"code":429,"message":"rate limited"}}`)
		p := &openrouterProvider{model: "openai/gpt-6.1-sol", apiKey: "or-key"}
		_, err := p.Complete(context.Background(), openrouterRequest())
		if !IsTransient(err) || len(*bodies) != maxAttempts {
			t.Errorf("err = %v after %d request(s), want a transient error after %d", err, len(*bodies), maxAttempts)
		}
	})

	t.Run("schema rejected", func(t *testing.T) {
		bodies := openrouterServer(t, `{"error":{"code":400,"message":"response_format json_schema is not supported by this model"}}`, ok)
		p := &openrouterProvider{model: "acme/plain-chat", apiKey: "or-key"}
		resp, err := p.Complete(context.Background(), openrouterRequest())
		if err != nil {
			t.Fatalf("Complete: %v", err)
		}
		var second chatRequest
		if err := json.Unmarshal((*bodies)[1], &second); err != nil {
			t.Fatal(err)
		}
		if len(*bodies) != 2 || resp.SchemaEnforced || second.ResponseFormat.Type != chatFormatJSONObject {
			t.Errorf("requests = %d enforced = %v format = %+v, want one resend without the schema", len(*bodies), resp.SchemaEnforced, second.ResponseFormat)
		}
	})

	t.Run("not transient", func(t *testing.T) {
		bodies := openrouterServer(t, `{"error":{"code":402,"message":"Insufficient credits"}}`)
		p := &openrouterProvider{model: "openai/gpt-6.1-sol", apiKey: "or-key"}
		_, err := p.Complete(context.Background(), openrouterRequest())
		if err == nil || IsTransient(err) || !strings.Contains(err.Error(), "Insufficient credits") || len(*bodies) != 1 {
			t.Errorf("err = %v after %d request(s), want one permanent error naming the cause", err, len(*bodies))
		}
	})
}

func TestNewProvider_OpenRouter(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "")
	if _, err := NewProvider("openrouter:openai/gpt-6.1-sol"); err == nil || !strings.Contains(err.Error(), "OPENROUTER_API_KEY") {
		t.Fatalf("err = %v, want a missing-key error", err)
	}
	t.Setenv("OPENROUTER_API_KEY", "or-key")
	p, err := NewProvider("openrouter:anthropic/claude-opus-5.5:nitro")
	if err != nil {
		t.Fatal(err)
	}
	if got := p.(*openrouterProvider).model; got != "anthropic/claude-opus-5.5:nitro" {
		t.Errorf("model = %q, want the variant kept", got)
	}
}

func TestOpenRouterProviderSelection(t *testing.T) {
	if !IsSupportedProvider("OpenRouter") {
		t.Error("openrouter is not a supported provider")
	}
	if got := DefaultModelForProvider("openrouter"); got != "openai/gpt-6.1-sol" {
		t.Errorf("default model = %q", got)
	}
	for model, want := range map[string]string{
		"anthropic/claude-opus-5.5": "openrouter",
		"openai/gpt-6.1-sol":        "openrouter",
		"gpt-6.1-sol":               "openai",
		"claude-opus-5-5":           "anthropic",
	} {
		if got := ProviderForModel(model); got != want {
			t.Errorf("ProviderForModel(%q) = %q, want %q", model, got, want)
		}
	}
	for model, want := range map[string]bool{
		"anthropic/claude-opus-5.5":  true,
		"~anthropic/claude-sonnet-x": true,
		"openai/gpt-6.1-sol":         false,
		"google/gemini-3.8-flash":    false,
	} {
		if got := openrouterNeedsBreakpoint(model); got != want {
			t.Errorf("openrouterNeedsBreakpoint(%q) = %v", model, got)
		}
	}
}

func TestListModelsOpenRouter(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "or-key")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer or-key" {
			t.Errorf("Authorization = %q", got)
		}
		_, _ = w.Write([]byte(`{"data":[
			{"id":"openai/gpt-6.1-sol","name":"OpenAI: GPT-6.1 Sol","supported_parameters":["max_tokens","response_format","structured_outputs"],"architecture":{"output_modalities":["text"]}},
			{"id":"openai/gpt-6.1-sol:batch","name":"batch","supported_parameters":["response_format"],"architecture":{"output_modalities":["text"]}},
			{"id":"acme/image-maker","name":"image","supported_parameters":["response_format"],"architecture":{"output_modalities":["image"]}},
			{"id":"acme/plain-chat","name":"no JSON","supported_parameters":["max_tokens"],"architecture":{"output_modalities":["text"]}},
			{"id":"anthropic/claude-opus-5.5","name":"Anthropic: Claude Opus 5.5","supported_parameters":["structured_outputs"],"architecture":{"output_modalities":["text"]}}
		]}`))
	}))
	defer server.Close()
	old := openrouterModelsAPIURL
	SetOpenRouterModelsAPIURL(server.URL)
	t.Cleanup(func() { SetOpenRouterModelsAPIURL(old) })

	models, err := ListModels(context.Background(), "openrouter")
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if len(models) != 2 || models[0].ID != "anthropic/claude-opus-5.5" || models[1].ID != "openai/gpt-6.1-sol" || models[1].DisplayName != "OpenAI: GPT-6.1 Sol" {
		t.Fatalf("models = %#v, want the two text models that take JSON", models)
	}
}

// OpenRouter refuses a request with 402 both when the account is out of
// credit and when credit is only reserved by requests still in progress. The
// second clears by itself, so it is retried, honoring Retry-After; the first
// is not.
func TestOpenRouterComplete_InFlightCreditLimitIsRetried(t *testing.T) {
	fastRetries(t)
	type reply struct {
		status     int
		retryAfter string
		body       string
	}
	ok := reply{http.StatusOK, "", `{"model":"deepseek/deepseek-v4-pro-0813","choices":[{"message":{"role":"assistant","content":"{}"},"finish_reason":"stop"}]}`}
	inFlight := reply{http.StatusPaymentRequired, "0", `{"error":{"code":402,"message":"This request would exceed your available credits given your current in-flight requests. Retry after in-flight requests settle, or add credits.","metadata":{"limit_source":"openrouter_in_flight_budget"}}}`}
	inFlightNoMetadata := reply{http.StatusPaymentRequired, "", `{"error":{"code":402,"message":"This request would exceed your available credits given your current in-flight requests."}}`}
	outOfCredit := reply{http.StatusPaymentRequired, "", `{"error":{"code":402,"message":"Insufficient credits. Add more using https://openrouter.ai/settings/credits"}}`}

	serve := func(t *testing.T, replies ...reply) *int {
		t.Helper()
		calls := new(int)
		var mu sync.Mutex
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			*calls++
			rp := replies[min(*calls, len(replies))-1]
			mu.Unlock()
			if rp.retryAfter != "" {
				w.Header().Set("Retry-After", rp.retryAfter)
			}
			w.WriteHeader(rp.status)
			_, _ = w.Write([]byte(rp.body))
		}))
		t.Cleanup(srv.Close)
		original := OpenRouterAPIURL()
		SetOpenRouterAPIURL(srv.URL)
		t.Cleanup(func() { SetOpenRouterAPIURL(original) })
		return calls
	}
	provider := &openrouterProvider{model: "deepseek/deepseek-v4-pro-0813", apiKey: "or-key"}

	t.Run("in-flight limit, then success", func(t *testing.T) {
		calls := serve(t, inFlight, inFlightNoMetadata, ok)
		resp, err := provider.Complete(context.Background(), openrouterRequest())
		if err != nil {
			t.Fatalf("Complete: %v", err)
		}
		if *calls != 3 || resp.Retries != 2 {
			t.Errorf("requests = %d retries = %d, want 3 and 2", *calls, resp.Retries)
		}
	})

	t.Run("in-flight limit reported in a 200 response", func(t *testing.T) {
		inBody := reply{http.StatusOK, "", `{"error":{"code":402,"message":"This request would exceed your available credits given your current in-flight requests.","metadata":{"limit_source":"openrouter_in_flight_budget"}}}`}
		calls := serve(t, inBody, ok)
		resp, err := provider.Complete(context.Background(), openrouterRequest())
		if err != nil {
			t.Fatalf("Complete: %v", err)
		}
		if *calls != 2 || resp.Retries != 1 {
			t.Errorf("requests = %d retries = %d, want 2 and 1", *calls, resp.Retries)
		}
	})

	t.Run("in-flight limit every time", func(t *testing.T) {
		calls := serve(t, inFlight)
		_, err := provider.Complete(context.Background(), openrouterRequest())
		if !IsTransient(err) || *calls != maxAttempts || !strings.Contains(err.Error(), "in-flight requests") {
			t.Errorf("err = %v after %d request(s), want a transient error after %d", err, *calls, maxAttempts)
		}
	})

	t.Run("out of credit", func(t *testing.T) {
		calls := serve(t, outOfCredit, ok)
		_, err := provider.Complete(context.Background(), openrouterRequest())
		if err == nil || IsTransient(err) || *calls != 1 || !strings.Contains(err.Error(), "Insufficient credits") {
			t.Errorf("err = %v after %d request(s), want one permanent error", err, *calls)
		}
	})
}
