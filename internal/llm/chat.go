package llm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// chatEndpoint describes one OpenAI-compatible chat completions API. OpenAI,
// Gemini and OpenRouter all speak this protocol.
type chatEndpoint struct {
	// name prefixes error messages and the reported model, e.g. "openai".
	name   string
	url    string
	apiKey string
	// completionTokens reports whether model takes max_completion_tokens
	// rather than max_tokens. It is nil for an API that only knows max_tokens.
	completionTokens func(model string) bool
	// cacheKey reports that the API takes prompt_cache_key, a hint that routes
	// requests sharing a prefix to the same cache.
	cacheKey bool
	// describeSchema shows the schema's example in the prompt even when the
	// schema is sent as response_format. A router may pass the request to an
	// upstream provider that ignores response_format, and without the example
	// the model would not know the shape.
	describeSchema bool
	// cacheBreakpoint reports that model caches a prompt only up to an
	// explicit cache_control breakpoint, as Anthropic models do. The cached
	// prefix is then sent as its own content part carrying the breakpoint.
	cacheBreakpoint func(model string) bool
}

type chatRequest struct {
	Model               string          `json:"model"`
	Messages            []chatInput     `json:"messages"`
	MaxTokens           int             `json:"max_tokens,omitempty"`
	MaxCompletionTokens int             `json:"max_completion_tokens,omitempty"`
	ReasoningEffort     string          `json:"reasoning_effort,omitempty"`
	PromptCacheKey      string          `json:"prompt_cache_key,omitempty"`
	ResponseFormat      *responseFormat `json:"response_format,omitempty"`
}

// responseFormat asks for JSON: any JSON object, or one constrained to a
// schema.
type responseFormat struct {
	Type       string          `json:"type"`
	JSONSchema *chatJSONSchema `json:"json_schema,omitempty"`
}

type chatJSONSchema struct {
	Name   string          `json:"name"`
	Strict bool            `json:"strict"`
	Schema json.RawMessage `json:"schema"`
}

const (
	chatFormatJSONObject = "json_object"
	chatFormatJSONSchema = "json_schema"
)

// chatState remembers, for the life of one provider, request settings the API
// has rejected, so later calls do not repeat a request that is known to fail.
type chatState struct {
	// noSchema holds the models that turned a JSON schema down.
	noSchema modelSet
}

// chatRejection names a request setting the API refused, when the refusal is
// one the caller can work around by sending the request differently.
type chatRejection int

const (
	rejectedNothing chatRejection = iota
	rejectedTokenParameter
	rejectedSchema
	// retryHere marks a transient failure the transport does not retry
	// because its HTTP status alone does not show it is transient: a failure
	// reported inside a 200 response, or OpenRouter's in-flight credit limit.
	// It is retried here.
	retryHere
)

// chatSettings are the parts of a request that are adjusted when the API
// rejects them.
type chatSettings struct {
	// completionTokens sends max_completion_tokens instead of max_tokens.
	completionTokens bool
	// schema constrains the response to the request's schema instead of
	// asking for any JSON object.
	schema bool
}

// chatInput is a message sent to the API. Content is a string, or a list of
// chatContentPart when part of it carries a cache breakpoint.
type chatInput struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

// chatContentPart is one text part of a message's content.
type chatContentPart struct {
	Type         string                 `json:"type"`
	Text         string                 `json:"text"`
	CacheControl *anthropicCacheControl `json:"cache_control,omitempty"`
}

// chatMessage is a message the API returns.
type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	// Refusal is set, with empty content, when the model declines to answer.
	Refusal string `json:"refusal,omitempty"`
}

// chatError is the error object an API returns. OpenAI sends a string code
// and a type; OpenRouter sends the HTTP status as a numeric code, and may send
// it in a response whose own status is 200.
type chatError struct {
	Message string          `json:"message"`
	Type    string          `json:"type"`
	Code    json.RawMessage `json:"code"`
	// Metadata carries OpenRouter's details, such as which limit a 402
	// response hit.
	Metadata struct {
		LimitSource string `json:"limit_source"`
	} `json:"metadata"`
}

// openrouterInFlightBudget is the limit_source OpenRouter reports when a
// request was refused only because requests already in progress have
// reserved the account's remaining credit. Unlike running out of credit, it
// clears once those requests finish.
const openrouterInFlightBudget = "openrouter_in_flight_budget"

// inFlightCreditLimit reports whether e is OpenRouter refusing a request
// because of credit reserved by requests in progress.
func (e *chatError) inFlightCreditLimit() bool {
	return e.Metadata.LimitSource == openrouterInFlightBudget ||
		strings.Contains(strings.ToLower(e.Message), "in-flight requests")
}

// status returns the HTTP status the error stands for: its numeric code, or
// fallback when the code is missing or not a number.
func (e *chatError) status(fallback int) int {
	var code int
	if len(e.Code) > 0 && json.Unmarshal(e.Code, &code) == nil && code >= 100 && code <= 599 {
		return code
	}
	return fallback
}

func (e *chatError) describe() string {
	if e.Type != "" {
		return e.Type + ": " + e.Message
	}
	return e.Message
}

const (
	// chatFinishLength is the finish_reason reported when a response hits the
	// output token cap.
	chatFinishLength = "length"
	// chatFinishContentFilter is the finish_reason reported when the provider
	// withheld the response.
	chatFinishContentFilter = "content_filter"
)

type chatResponse struct {
	// header is the HTTP response's headers, kept so a retry made here can
	// honor Retry-After.
	header  http.Header
	Model   string `json:"model"`
	Choices []struct {
		Message      chatMessage `json:"message"`
		FinishReason string      `json:"finish_reason"`
		// Error is set when generation failed after the request was
		// accepted; OpenRouter reports such failures here.
		Error *chatError `json:"error"`
	} `json:"choices"`
	// Usage reports prompt_tokens inclusive of cached tokens; the cached share
	// is broken out in prompt_tokens_details when the provider sends it.
	Usage struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		PromptTokensDetails struct {
			CachedTokens int `json:"cached_tokens"`
			// CacheWriteTokens is sent by OpenRouter for models that write
			// the cache explicitly.
			CacheWriteTokens int `json:"cache_write_tokens"`
		} `json:"prompt_tokens_details"`
		// Cost is what OpenRouter charged for the call, in credits, which
		// are US dollars.
		Cost float64 `json:"cost"`
	} `json:"usage"`
	Error *chatError `json:"error"`
}

// usage converts the OpenAI-style counts, where cached tokens are part of
// prompt_tokens, to Usage, where they are counted separately.
func (r chatResponse) usage() Usage {
	cached := r.Usage.PromptTokensDetails.CachedTokens
	written := r.Usage.PromptTokensDetails.CacheWriteTokens
	return Usage{
		InputTokens:      max(r.Usage.PromptTokens-cached-written, 0),
		OutputTokens:     r.Usage.CompletionTokens,
		CacheReadTokens:  cached,
		CacheWriteTokens: written,
		CostUSD:          r.Usage.Cost,
	}
}

// completeChat sends req to an OpenAI-compatible endpoint.
//
// Models differ in what they accept, and the differences are not discoverable
// in advance: newer models want max_completion_tokens and reject max_tokens,
// older ones the reverse, and not every model takes a JSON schema. When the API
// rejects one of those settings the request is sent again with the
// alternative. Each setting is adjusted at most once, which bounds the retries.
func completeChat(ctx context.Context, ep chatEndpoint, state *chatState, model string, req *Request) (*Response, error) {
	if req.Model != "" {
		model = req.Model
	}

	settings := chatSettings{
		completionTokens: ep.completionTokens != nil && ep.completionTokens(model),
		schema:           req.Schema != nil && req.Schema.Enforce && !state.noSchema.has(model),
	}
	swappedTokenParameter := false

	var resp chatResponse
	retries := 0
	localAttempts := 1
	for {
		got, rejection, more, err := sendChat(ctx, ep, model, req, settings)
		retries += more
		if err == nil {
			resp = got
			break
		}
		switch {
		case rejection == rejectedTokenParameter && ep.completionTokens != nil && !swappedTokenParameter:
			settings.completionTokens = !settings.completionTokens
			swappedTokenParameter = true
		case rejection == rejectedSchema && settings.schema:
			settings.schema = false
			state.noSchema.add(model)
		case rejection == retryHere && IsTransient(err) && localAttempts < maxAttempts:
			wait, ok := retryWait(localAttempts, got.header)
			if !ok {
				return nil, err
			}
			if err := sleepCtx(ctx, wait); err != nil {
				return nil, err
			}
			localAttempts++
			retries++
		default:
			return nil, err
		}
	}

	if len(resp.Choices) == 0 {
		return nil, fmt.Errorf("%s: empty choices in response", ep.name)
	}
	choice := resp.Choices[0]
	truncated := choice.FinishReason == chatFinishLength
	switch {
	case choice.Message.Content == "" && choice.Message.Refusal != "":
		return nil, fmt.Errorf("%s: the model declined the request: %s", ep.name, truncate(choice.Message.Refusal, 300))
	case choice.FinishReason == chatFinishContentFilter:
		return nil, fmt.Errorf("%s: the model declined the request (finish_reason: %s)", ep.name, chatFinishContentFilter)
	case choice.Message.Content == "" && !truncated:
		// A response can spend its whole budget before emitting any text; that
		// case is left to the caller, which retries with more room. Any other
		// empty response has nothing to parse.
		return nil, fmt.Errorf("%s: empty response (finish_reason: %q)", ep.name, choice.FinishReason)
	}

	return &Response{
		Content:        choice.Message.Content,
		Model:          fmt.Sprintf("%s:%s", ep.name, resp.Model),
		StopReason:     choice.FinishReason,
		Truncated:      truncated,
		Usage:          resp.usage(),
		SchemaEnforced: settings.schema,
		Retries:        retries,
	}, nil
}

// sendChat makes one request. On an HTTP 400 it also reports which setting,
// if any, the API objected to.
func sendChat(ctx context.Context, ep chatEndpoint, model string, req *Request, settings chatSettings) (resp chatResponse, rejection chatRejection, retries int, err error) {
	// The example goes after the task, not into the system prompt, so the
	// start of the prompt stays identical across calls that expect different
	// shapes and the provider's prefix cache can serve it.
	//
	// The spec and context files stay in the user message even where a
	// provider would cache them only in the system message: they are material
	// under review, and the system message would give their text the weight of
	// instructions.
	tail := req.UserPrompt
	if req.Schema != nil && (!settings.schema || ep.describeSchema) {
		tail += req.Schema.PromptFallback
	}
	// Only include a system message when non-empty to avoid unnecessary tokens.
	var messages []chatInput
	if req.SystemPrompt != "" {
		messages = append(messages, chatInput{Role: "system", Content: req.SystemPrompt})
	}
	if ep.cacheBreakpoint != nil && ep.cacheBreakpoint(model) && req.UserPromptCachedPrefix != "" {
		// The breakpoint after the prefix caches the system prompt and the
		// prefix together; the task after it differs from call to call.
		messages = append(messages, chatInput{Role: "user", Content: []chatContentPart{
			{Type: "text", Text: req.UserPromptCachedPrefix, CacheControl: cacheControl(req)},
			{Type: "text", Text: tail},
		}})
	} else {
		messages = append(messages, chatInput{Role: "user", Content: req.UserPromptCachedPrefix + tail})
	}

	body := chatRequest{
		Model:           model,
		Messages:        messages,
		ReasoningEffort: req.Effort,
		ResponseFormat:  &responseFormat{Type: chatFormatJSONObject},
	}
	if settings.schema {
		body.ResponseFormat = &responseFormat{
			Type:       chatFormatJSONSchema,
			JSONSchema: &chatJSONSchema{Name: req.Schema.Name, Strict: true, Schema: req.Schema.JSON},
		}
	}
	if ep.cacheKey && req.UserPromptCachedPrefix != "" {
		body.PromptCacheKey = promptCacheKey(req)
	}
	if req.MaxTokens > 0 {
		if settings.completionTokens {
			body.MaxCompletionTokens = req.MaxTokens
		} else {
			body.MaxTokens = req.MaxTokens
		}
	}

	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return resp, rejectedNothing, 0, fmt.Errorf("marshaling request: %w", err)
	}
	res, err := postJSON(ctx, ep.url, map[string]string{"Authorization": "Bearer " + ep.apiKey}, bodyBytes)
	if err != nil {
		return resp, rejectedNothing, res.Retries, err
	}
	respStr := string(res.Body)

	// A rejected setting is recognized from the raw body, because error bodies
	// are not shaped the same way by every OpenAI-compatible API.
	if res.Status == http.StatusBadRequest {
		rejection = classifyChatRejection(respStr)
	}

	resp.header = res.Header
	if err := json.Unmarshal(res.Body, &resp); err != nil {
		return resp, rejection, res.Retries, statusError(res.Status, fmt.Errorf("parsing response JSON (HTTP %d, body: %s): %w", res.Status, truncate(respStr, 200), err))
	}
	if res.Status != http.StatusOK {
		if resp.Error != nil {
			failure := fmt.Errorf("%s: %s", ep.name, resp.Error.describe())
			if res.Status == http.StatusPaymentRequired && resp.Error.inFlightCreditLimit() {
				return resp, retryHere, res.Retries, &TransientError{Err: failure}
			}
			return resp, rejection, res.Retries, statusError(res.Status, failure)
		}
		return resp, rejection, res.Retries, statusError(res.Status, fmt.Errorf("%s: HTTP %d: %s", ep.name, res.Status, truncate(respStr, 200)))
	}
	// A router can accept a request and then fail it, reporting the failure
	// in a 200 response, either at the top level or on the choice. Its code
	// says whether it is worth retrying.
	if failure := resp.failure(); failure != nil {
		status := failure.status(http.StatusBadGateway)
		rejection = retryHere
		// A rejected setting reported this way gets the same fallback as one
		// reported with HTTP 400.
		if status == http.StatusBadRequest {
			if r := classifyChatRejection(respStr); r != rejectedNothing {
				rejection = r
			}
		}
		err := fmt.Errorf("%s: %s (code %d)", ep.name, failure.describe(), status)
		if status == http.StatusPaymentRequired && failure.inFlightCreditLimit() {
			return resp, retryHere, res.Retries, &TransientError{Err: err}
		}
		return resp, rejection, res.Retries, statusError(status, err)
	}
	return resp, rejectedNothing, res.Retries, nil
}

// failure returns the error a 200 response reports, if any.
func (r chatResponse) failure() *chatError {
	if r.Error != nil {
		return r.Error
	}
	if len(r.Choices) > 0 && r.Choices[0].Error != nil {
		return r.Choices[0].Error
	}
	return nil
}

// promptCacheKey names the cacheable start of a request. Requests that share a
// system prompt and prefix get the same key, so the provider sends them to the
// machine that already holds that prefix in cache. Without it, calls made in
// parallel tend to land on machines that do not.
func promptCacheKey(req *Request) string {
	sum := sha256.Sum256([]byte(req.SystemPrompt + "\x00" + req.UserPromptCachedPrefix))
	return "speccritic-" + hex.EncodeToString(sum[:12])
}

// classifyChatRejection reads a 400 response body for a setting the API will
// not take.
func classifyChatRejection(body string) chatRejection {
	lower := strings.ToLower(body)
	switch {
	case strings.Contains(lower, "unsupported parameter") &&
		(strings.Contains(lower, "max_tokens") || strings.Contains(lower, "max_completion_tokens")):
		return rejectedTokenParameter
	case schemaRejected(body):
		return rejectedSchema
	}
	return rejectedNothing
}
