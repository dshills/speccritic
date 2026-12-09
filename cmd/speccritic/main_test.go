package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	llmpkg "github.com/dshills/speccritic/internal/llm"
	"github.com/dshills/speccritic/internal/schema"
)

// testdataDir is the root of the testdata directory.
const testdataDir = "../../testdata"

// setupMockAnthropicServer starts a test HTTP server that returns the given
// response body for every POST request. It sets anthropicAPIURL to the test
// server's URL and resets it on cleanup.
func setupMockAnthropicServer(t *testing.T, responseBody []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(responseBody) //nolint:errcheck
	}))
	original := llmpkg.AnthropicAPIURL()
	llmpkg.SetAnthropicAPIURL(srv.URL)
	t.Cleanup(func() {
		srv.Close()
		llmpkg.SetAnthropicAPIURL(original)
	})
	return srv
}

// setupMockAnthropicServerCounting starts a server that always returns
// responseBody and counts the requests it serves.
func setupMockAnthropicServerCounting(t *testing.T, responseBody []byte) *int {
	t.Helper()
	calls := new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(responseBody) //nolint:errcheck
	}))
	original := llmpkg.AnthropicAPIURL()
	llmpkg.SetAnthropicAPIURL(srv.URL)
	t.Cleanup(func() {
		srv.Close()
		llmpkg.SetAnthropicAPIURL(original)
	})
	return calls
}

// setupMockAnthropicServerSequence starts a server that returns responses
// in sequence; after the last one it repeats the last entry.
func setupMockAnthropicServerSequence(t *testing.T, responses [][]byte) {
	t.Helper()
	idx := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		body := responses[idx]
		if idx < len(responses)-1 {
			idx++
		}
		w.Write(body) //nolint:errcheck
	}))
	original := llmpkg.AnthropicAPIURL()
	llmpkg.SetAnthropicAPIURL(srv.URL)
	t.Cleanup(func() {
		srv.Close()
		llmpkg.SetAnthropicAPIURL(original)
	})
}

// readFixture reads a file from testdata/llm/ relative to this test file.
func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(testdataDir, "llm", name))
	if err != nil {
		t.Fatalf("readFixture %s: %v", name, err)
	}
	return data
}

// specPath returns the absolute path to a file in testdata/specs/.
func specPath(name string) string {
	return filepath.Join(testdataDir, "specs", name)
}

// setTestEnv sets SPECCRITIC_LLM_PROVIDER, SPECCRITIC_LLM_MODEL, and ANTHROPIC_API_KEY for the test duration.
func setTestEnv(t *testing.T) {
	t.Helper()
	t.Setenv("SPECCRITIC_LLM_PROVIDER", "anthropic")
	t.Setenv("SPECCRITIC_LLM_MODEL", llmpkg.DefaultModel)
	t.Setenv("ANTHROPIC_API_KEY", "test-key-for-integration-tests")
}

// runCheckFlags returns a checkFlags populated with safe defaults for testing.
// TestMain points the review cache at a temporary directory, so no test reads
// a review another test or a real run stored, or writes to the user's cache.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "speccritic-cache-*")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("SPECCRITIC_CACHE_DIR", dir)
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// runCheckFlags returns the flags most CLI tests run with. Verification of
// CRITICAL findings and the review cache are off: these tests script exact
// model responses and count calls. Both are covered by their own tests.
func runCheckFlags() checkFlags {
	return checkFlags{
		verify:                  "off",
		noCache:                 true,
		format:                  "json",
		profileName:             "general",
		severityThreshold:       "info",
		maxTokens:               4096,
		preflight:               false,
		preflightMode:           "warn",
		completionMode:          "auto",
		completionTemplate:      "profile",
		completionMaxPatches:    8,
		completionOpenDecisions: true,
	}
}

// --- Tests ---

func TestRunCheck_BadSpec_INVALID(t *testing.T) {
	setTestEnv(t)
	setupMockAnthropicServer(t, readFixture(t, "anthropic_response_bad.json"))

	flags := runCheckFlags()
	flags.out = filepath.Join(t.TempDir(), "out.json")

	err := runCheck(specPath("bad_spec.md"), flags)
	if err != nil {
		t.Fatalf("runCheck returned error: %v", err)
	}

	data, err := os.ReadFile(flags.out)
	if err != nil {
		t.Fatalf("reading output: %v", err)
	}

	var report schema.Report
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, data)
	}
	if report.Summary.Verdict != schema.VerdictInvalid {
		t.Errorf("expected INVALID, got %s", report.Summary.Verdict)
	}
	if report.Summary.CriticalCount < 2 {
		t.Errorf("expected ≥ 2 critical issues, got %d", report.Summary.CriticalCount)
	}
}

func TestRunCheck_GoodSpec_VALID(t *testing.T) {
	setTestEnv(t)
	setupMockAnthropicServer(t, readFixture(t, "anthropic_response_good.json"))

	flags := runCheckFlags()
	flags.out = filepath.Join(t.TempDir(), "out.json")

	err := runCheck(specPath("good_spec.md"), flags)
	if err != nil {
		t.Fatalf("runCheck returned error: %v", err)
	}

	data, err := os.ReadFile(flags.out)
	if err != nil {
		t.Fatalf("reading output: %v", err)
	}

	var report schema.Report
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	if report.Summary.Verdict != schema.VerdictValid {
		t.Errorf("expected VALID, got %s", report.Summary.Verdict)
	}
}

func TestValidateFlagsConvergenceOnRequiresPreviousReport(t *testing.T) {
	flags := runCheckFlags()
	flags.convergenceMode = "on"
	err := validateFlags(flags)
	if err == nil || !strings.Contains(err.Error(), "convergence-from") {
		t.Fatalf("error = %v", err)
	}
}

func TestValidateFlagsConvergenceBadMode(t *testing.T) {
	flags := runCheckFlags()
	flags.convergenceMode = "bad"
	err := validateFlags(flags)
	if err == nil || !strings.Contains(err.Error(), "convergence mode") {
		t.Fatalf("error = %v", err)
	}
}

func TestRunCheck_MarkdownFormat(t *testing.T) {
	setTestEnv(t)
	setupMockAnthropicServer(t, readFixture(t, "anthropic_response_bad.json"))

	flags := runCheckFlags()
	flags.format = "md"
	flags.out = filepath.Join(t.TempDir(), "out.md")

	if err := runCheck(specPath("bad_spec.md"), flags); err != nil {
		t.Fatalf("runCheck: %v", err)
	}

	data, err := os.ReadFile(flags.out)
	if err != nil {
		t.Fatalf("reading output: %v", err)
	}
	s := string(data)
	if !strings.Contains(s, "# SpecCritic Report") {
		t.Errorf("markdown missing header")
	}
	if !strings.Contains(s, "INVALID") {
		t.Errorf("markdown missing verdict")
	}
}

func TestRunCheck_FailOn_INVALID(t *testing.T) {
	setTestEnv(t)
	setupMockAnthropicServer(t, readFixture(t, "anthropic_response_bad.json"))

	flags := runCheckFlags()
	flags.failOn = "INVALID"
	flags.out = filepath.Join(t.TempDir(), "out.json")

	err := runCheck(specPath("bad_spec.md"), flags)
	if err == nil {
		t.Fatal("expected non-nil error for --fail-on INVALID with INVALID verdict")
	}
	var ee *exitErr
	if asExitErr(err, &ee) {
		if ee.code != 2 {
			t.Errorf("expected exit code 2, got %d", ee.code)
		}
	} else {
		t.Errorf("expected exitErr, got %T: %v", err, err)
	}
}

func TestRunCheck_FailOn_DoesNotTriggerOnVALID(t *testing.T) {
	setTestEnv(t)
	setupMockAnthropicServer(t, readFixture(t, "anthropic_response_good.json"))

	flags := runCheckFlags()
	flags.failOn = "INVALID" // threshold; VALID does not meet it
	flags.out = filepath.Join(t.TempDir(), "out.json")

	err := runCheck(specPath("good_spec.md"), flags)
	if err != nil {
		t.Errorf("expected no error for VALID verdict with --fail-on INVALID, got: %v", err)
	}
}

func TestRunCheck_SeverityThreshold_FiltersOutput(t *testing.T) {
	setTestEnv(t)
	setupMockAnthropicServer(t, readFixture(t, "anthropic_response_bad.json"))

	flags := runCheckFlags()
	flags.severityThreshold = "critical" // only CRITICAL issues in output
	flags.out = filepath.Join(t.TempDir(), "out.json")

	if err := runCheck(specPath("bad_spec.md"), flags); err != nil {
		t.Fatalf("runCheck: %v", err)
	}

	data, _ := os.ReadFile(flags.out)
	var report schema.Report
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("bad JSON: %v", err)
	}

	// All emitted issues must be CRITICAL.
	for _, iss := range report.Issues {
		if iss.Severity != schema.SeverityCritical {
			t.Errorf("issue %s has severity %s, expected only CRITICAL", iss.ID, iss.Severity)
		}
	}

	// Summary counts still reflect all issues (pre-filter). The mock produces
	// no warn/info issues, so the counts are trivially consistent — no assertion.

	// severity_threshold captured in Input.
	if report.Input.SeverityThreshold != "critical" {
		t.Errorf("Input.SeverityThreshold = %q, want critical", report.Input.SeverityThreshold)
	}
}

func TestRunCheck_PatchOut(t *testing.T) {
	setTestEnv(t)

	// Use a fixture that includes a patch with text that appears in bad_spec.md.
	const patchFixture = `{
  "id": "msg_patch",
  "model": "claude-sonnet-4-20250514",
  "content": [{"type": "text", "text": "{\"issues\":[{\"id\":\"ISSUE-0001\",\"severity\":\"CRITICAL\",\"category\":\"NON_TESTABLE_REQUIREMENT\",\"title\":\"Vague\",\"description\":\"vague\",\"evidence\":[{\"path\":\"bad_spec.md\",\"line_start\":5,\"line_end\":5,\"quote\":\"fast\"}],\"impact\":\"x\",\"recommendation\":\"y\",\"blocking\":true,\"tags\":[]}],\"questions\":[],\"patches\":[{\"issue_id\":\"ISSUE-0001\",\"before\":\"This system must perform well and be fast.\",\"after\":\"This system SHALL respond with P99 latency ≤ 200 ms.\"}]}"}],
  "stop_reason": "end_turn"
}`
	setupMockAnthropicServer(t, []byte(patchFixture))

	tmp := t.TempDir()
	flags := runCheckFlags()
	flags.patchOut = filepath.Join(tmp, "patches.txt")

	if err := runCheck(specPath("bad_spec.md"), flags); err != nil {
		t.Fatalf("runCheck: %v", err)
	}

	patchData, err := os.ReadFile(flags.patchOut)
	if err != nil {
		t.Fatalf("patch file not created: %v", err)
	}
	if len(patchData) == 0 {
		t.Error("patch file is empty")
	}

	// --patches off leaves the model's patches out of the report and the file.
	flags.patches = "off"
	flags.out = filepath.Join(tmp, "out.json")
	if err := runCheck(specPath("bad_spec.md"), flags); err != nil {
		var ee *exitErr
		if !asExitErr(err, &ee) || ee.code != 0 {
			t.Fatalf("runCheck with --patches off: %v", err)
		}
	}
	if report := readJSONReport(t, flags.out); len(report.Patches) != 0 {
		t.Errorf("patches = %#v with --patches off, want none", report.Patches)
	}
	if data, _ := os.ReadFile(flags.patchOut); len(data) != 0 {
		t.Errorf("patch file = %q with --patches off, want it empty", data)
	}
}

func TestRunCheck_Debug_DoesNotFail(t *testing.T) {
	setTestEnv(t)
	setupMockAnthropicServer(t, readFixture(t, "anthropic_response_good.json"))

	flags := runCheckFlags()
	flags.debug = true
	flags.out = filepath.Join(t.TempDir(), "out.json")

	// Debug dumps to stderr; just ensure it doesn't cause an error.
	if err := runCheck(specPath("good_spec.md"), flags); err != nil {
		t.Errorf("runCheck with --debug: %v", err)
	}
}

func TestRunCheck_Offline_NoModelEnv_ExitsCode3(t *testing.T) {
	t.Setenv("SPECCRITIC_LLM_PROVIDER", "")
	t.Setenv("SPECCRITIC_LLM_MODEL", "")

	flags := runCheckFlags()
	flags.offline = true

	err := runCheck(specPath("good_spec.md"), flags)
	if err == nil {
		t.Fatal("expected error for --offline without SPECCRITIC_LLM_PROVIDER/SPECCRITIC_LLM_MODEL")
	}
	var ee *exitErr
	if asExitErr(err, &ee) {
		if ee.code != 3 {
			t.Errorf("expected exit code 3, got %d", ee.code)
		}
	} else {
		t.Errorf("expected exitErr, got %T", err)
	}
}

func TestRunCheck_PreflightOnly_DoesNotRequireModelEnv(t *testing.T) {
	t.Setenv("SPECCRITIC_LLM_PROVIDER", "")
	t.Setenv("SPECCRITIC_LLM_MODEL", "")

	specFile := filepath.Join(t.TempDir(), "SPEC.md")
	if err := os.WriteFile(specFile, []byte("TODO define upload validation.\n"), 0o644); err != nil {
		t.Fatalf("write spec: %v", err)
	}

	flags := runCheckFlags()
	flags.preflight = true
	flags.preflightMode = "only"
	flags.out = filepath.Join(t.TempDir(), "out.json")

	if err := runCheck(specFile, flags); err != nil {
		t.Fatalf("runCheck: %v", err)
	}

	data, err := os.ReadFile(flags.out)
	if err != nil {
		t.Fatalf("reading output: %v", err)
	}
	var report schema.Report
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("bad JSON: %v", err)
	}
	if report.Meta.Model != "preflight" {
		t.Fatalf("model = %q, want preflight", report.Meta.Model)
	}
	if !reportHasIssue(report.Issues, "PREFLIGHT-TODO-001") {
		t.Fatalf("issues = %#v, want PREFLIGHT-TODO-001", report.Issues)
	}
}

func TestRunCheck_InvalidPreflightMode_ExitsCode3(t *testing.T) {
	flags := runCheckFlags()
	flags.preflight = true
	flags.preflightMode = "fast"

	err := runCheck(specPath("good_spec.md"), flags)
	if err == nil {
		t.Fatal("expected error for invalid --preflight-mode")
	}
	var ee *exitErr
	if asExitErr(err, &ee) {
		if ee.code != 3 {
			t.Errorf("expected exit code 3, got %d", ee.code)
		}
	} else {
		t.Errorf("expected exitErr, got %T", err)
	}
}

func TestApplyEnvDefaultsPreflightIgnore(t *testing.T) {
	t.Setenv("SPECCRITIC_PREFLIGHT_IGNORE", "PREFLIGHT-TODO-001, PREFLIGHT-WEAK-001")

	cmd := &cobra.Command{Use: "check"}
	cmd.Flags().StringArray("preflight-ignore", nil, "")
	flags := runCheckFlags()

	applyEnvDefaults(cmd, &flags)

	if len(flags.preflightIgnore) != 2 {
		t.Fatalf("preflightIgnore = %#v, want two IDs", flags.preflightIgnore)
	}
	if flags.preflightIgnore[0] != "PREFLIGHT-TODO-001" || flags.preflightIgnore[1] != "PREFLIGHT-WEAK-001" {
		t.Fatalf("preflightIgnore = %#v", flags.preflightIgnore)
	}
}

func TestApplyEnvDefaultsDoesNotMixModelFlagWithProviderEnv(t *testing.T) {
	t.Setenv("SPECCRITIC_LLM_PROVIDER", "anthropic")
	t.Setenv("SPECCRITIC_LLM_MODEL", llmpkg.DefaultModel)

	cmd := &cobra.Command{Use: "check"}
	flags := runCheckFlags()
	cmd.Flags().StringVar(&flags.llmProvider, "llm-provider", "", "")
	cmd.Flags().StringVar(&flags.llmModel, "llm-model", "", "")
	if err := cmd.Flags().Set("llm-model", "gpt-5"); err != nil {
		t.Fatalf("set llm-model: %v", err)
	}

	applyEnvDefaults(cmd, &flags)

	if flags.llmProvider != "" || flags.llmModel != "gpt-5" {
		t.Fatalf("provider/model = %q/%q, want empty/gpt-5", flags.llmProvider, flags.llmModel)
	}
}

func TestValidateFlagsCompletion(t *testing.T) {
	flags := runCheckFlags()
	flags.completionMode = "sometimes"
	if err := validateFlags(flags); err == nil || !strings.Contains(err.Error(), "--completion-mode") {
		t.Fatalf("expected completion mode validation error, got %v", err)
	}

	flags = runCheckFlags()
	flags.completionTemplate = "custom"
	if err := validateFlags(flags); err == nil || !strings.Contains(err.Error(), "--completion-template") {
		t.Fatalf("expected completion template validation error, got %v", err)
	}

	flags = runCheckFlags()
	flags.completionMaxPatches = -1
	if err := validateFlags(flags); err == nil || !strings.Contains(err.Error(), "--completion-max-patches") {
		t.Fatalf("expected completion max patches validation error, got %v", err)
	}
}

func TestApplyEnvDefaultsCompletion(t *testing.T) {
	t.Setenv("SPECCRITIC_COMPLETION_SUGGESTIONS", "true")
	t.Setenv("SPECCRITIC_COMPLETION_MODE", "on")
	t.Setenv("SPECCRITIC_COMPLETION_TEMPLATE", "backend-api")
	t.Setenv("SPECCRITIC_COMPLETION_MAX_PATCHES", "3")
	t.Setenv("SPECCRITIC_COMPLETION_OPEN_DECISIONS", "false")

	cmd := &cobra.Command{Use: "check"}
	flags := runCheckFlags()
	cmd.Flags().BoolVar(&flags.completionSuggestions, "completion-suggestions", false, "")
	cmd.Flags().StringVar(&flags.completionMode, "completion-mode", "auto", "")
	cmd.Flags().StringVar(&flags.completionTemplate, "completion-template", "profile", "")
	cmd.Flags().IntVar(&flags.completionMaxPatches, "completion-max-patches", 8, "")
	cmd.Flags().BoolVar(&flags.completionOpenDecisions, "completion-open-decisions", true, "")

	applyEnvDefaults(cmd, &flags)

	if !flags.completionSuggestions {
		t.Fatal("completionSuggestions = false, want true")
	}
	if flags.completionMode != "on" {
		t.Fatalf("completionMode = %q, want on", flags.completionMode)
	}
	if flags.completionTemplate != "backend-api" {
		t.Fatalf("completionTemplate = %q, want backend-api", flags.completionTemplate)
	}
	if flags.completionMaxPatches != 3 {
		t.Fatalf("completionMaxPatches = %d, want 3", flags.completionMaxPatches)
	}
	if flags.completionOpenDecisions {
		t.Fatal("completionOpenDecisions = true, want false")
	}
	if err := validateFlags(flags); err != nil {
		t.Fatalf("validateFlags: %v", err)
	}
}

func TestApplyEnvDefaultsCompletionInvalidEnv(t *testing.T) {
	t.Setenv("SPECCRITIC_COMPLETION_MAX_PATCHES", "nope")

	cmd := &cobra.Command{Use: "check"}
	flags := runCheckFlags()
	cmd.Flags().IntVar(&flags.completionMaxPatches, "completion-max-patches", 8, "")

	applyEnvDefaults(cmd, &flags)

	if err := validateFlags(flags); err == nil || !strings.Contains(err.Error(), "SPECCRITIC_COMPLETION_MAX_PATCHES") {
		t.Fatalf("expected invalid completion env error, got %v", err)
	}
}

func TestApplyEnvDefaultsCompletionCLITakesPrecedence(t *testing.T) {
	t.Setenv("SPECCRITIC_COMPLETION_MODE", "bad")

	cmd := &cobra.Command{Use: "check"}
	flags := runCheckFlags()
	cmd.Flags().StringVar(&flags.completionMode, "completion-mode", "auto", "")
	if err := cmd.Flags().Set("completion-mode", "off"); err != nil {
		t.Fatalf("set completion-mode: %v", err)
	}

	applyEnvDefaults(cmd, &flags)

	if flags.completionMode != "off" {
		t.Fatalf("completionMode = %q, want off", flags.completionMode)
	}
	if err := validateFlags(flags); err != nil {
		t.Fatalf("validateFlags: %v", err)
	}
}

func TestRunCheckCompletionPreflightPatchOut(t *testing.T) {
	specFile := writeTempSpec(t, "# Spec\n")
	flags := runCheckFlags()
	flags.preflight = true
	flags.preflightMode = "only"
	flags.completionSuggestions = true
	flags.out = filepath.Join(t.TempDir(), "out.json")
	flags.patchOut = filepath.Join(t.TempDir(), "completion.patch")

	if err := runCheck(specFile, flags); err != nil {
		t.Fatalf("runCheck: %v", err)
	}
	report := readJSONReport(t, flags.out)
	if report.Meta.Completion == nil || report.Meta.Completion.GeneratedPatches == 0 {
		t.Fatalf("completion meta = %#v patches=%#v", report.Meta.Completion, report.Patches)
	}
	patchData, err := os.ReadFile(flags.patchOut)
	if err != nil {
		t.Fatalf("read patchOut: %v", err)
	}
	if !strings.Contains(string(patchData), "# completion patch for") {
		t.Fatalf("patch output missing completion comment: %s", string(patchData))
	}
}

func TestRunCheckCompletionModeOffOmitsMetadata(t *testing.T) {
	specFile := writeTempSpec(t, "# Spec\n")
	flags := runCheckFlags()
	flags.preflight = true
	flags.preflightMode = "only"
	flags.completionSuggestions = true
	flags.completionMode = "off"
	flags.out = filepath.Join(t.TempDir(), "out.json")

	if err := runCheck(specFile, flags); err != nil {
		t.Fatalf("runCheck: %v", err)
	}
	report := readJSONReport(t, flags.out)
	if report.Meta.Completion != nil {
		t.Fatalf("completion meta = %#v, want nil", report.Meta.Completion)
	}
}

func TestRunCheckCompletionModeOnUnsafeExit3(t *testing.T) {
	specFile := writeTempSpec(t, "same\nsame\n")
	flags := runCheckFlags()
	flags.preflight = true
	flags.preflightMode = "only"
	flags.completionMode = "on"
	flags.out = filepath.Join(t.TempDir(), "out.json")

	err := runCheck(specFile, flags)
	var ee *exitErr
	if err == nil || !asExitErr(err, &ee) || ee.code != 3 {
		t.Fatalf("error = %#v, want exit code 3", err)
	}
}

func TestRunCheck_RetryOnInvalidResponse(t *testing.T) {
	setTestEnv(t)

	// First response is invalid JSON; second is a valid good response.
	invalid := readFixture(t, "anthropic_response_invalid.json")
	good := readFixture(t, "anthropic_response_good.json")
	setupMockAnthropicServerSequence(t, [][]byte{invalid, good})

	flags := runCheckFlags()
	flags.out = filepath.Join(t.TempDir(), "out.json")

	if err := runCheck(specPath("good_spec.md"), flags); err != nil {
		t.Fatalf("runCheck with retry: %v", err)
	}

	data, _ := os.ReadFile(flags.out)
	var report schema.Report
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("bad JSON: %v", err)
	}
	if report.Summary.Verdict != schema.VerdictValid {
		t.Errorf("expected VALID after retry, got %s", report.Summary.Verdict)
	}
}

func TestRunCheck_InvalidFormat_ExitsCode3(t *testing.T) {
	flags := runCheckFlags()
	flags.format = "xml"

	err := runCheck(specPath("good_spec.md"), flags)
	if err == nil {
		t.Fatal("expected error for --format xml")
	}
	var ee *exitErr
	if asExitErr(err, &ee) {
		if ee.code != 3 {
			t.Errorf("expected exit code 3, got %d", ee.code)
		}
	}
}

func TestRunCheck_MissingSpec_ExitsCode3(t *testing.T) {
	setTestEnv(t)
	flags := runCheckFlags()

	err := runCheck("/nonexistent/path/spec.md", flags)
	if err == nil {
		t.Fatal("expected error for missing spec file")
	}
	var ee *exitErr
	if asExitErr(err, &ee) {
		if ee.code != 3 {
			t.Errorf("expected exit code 3, got %d", ee.code)
		}
	}
}

func TestRunCheck_OutputContainsInputMetadata(t *testing.T) {
	setTestEnv(t)
	setupMockAnthropicServer(t, readFixture(t, "anthropic_response_good.json"))

	flags := runCheckFlags()
	flags.profileName = "backend-api"
	flags.strict = true
	flags.out = filepath.Join(t.TempDir(), "out.json")

	if err := runCheck(specPath("good_spec.md"), flags); err != nil {
		t.Fatalf("runCheck: %v", err)
	}

	data, _ := os.ReadFile(flags.out)
	var report schema.Report
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("bad JSON: %v", err)
	}

	if report.Input.Profile != "backend-api" {
		t.Errorf("Input.Profile = %q, want backend-api", report.Input.Profile)
	}
	if !report.Input.Strict {
		t.Error("Input.Strict = false, want true")
	}
	if report.Meta.Model == "" {
		t.Error("Meta.Model is empty")
	}
	if report.Tool != "speccritic" {
		t.Errorf("Tool = %q, want speccritic", report.Tool)
	}
}

// asExitErr is an errors.As helper for *exitErr.
func asExitErr(err error, out **exitErr) bool {
	return errors.As(err, out)
}

func writeTempSpec(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "SPEC.md")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatalf("write temp spec: %v", err)
	}
	return path
}

func readJSONReport(t *testing.T, path string) schema.Report {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	var report schema.Report
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("decode report: %v\n%s", err, data)
	}
	return report
}

func reportHasIssue(issues []schema.Issue, id string) bool {
	for _, issue := range issues {
		if issue.ID == id {
			return true
		}
	}
	return false
}

// Current models do not accept a sampling temperature. The flag stays so that
// existing invocations and scripts do not break, but it is deprecated, hidden
// from help, and has no effect.
func TestCheckCmdStillAcceptsDeprecatedTemperatureFlag(t *testing.T) {
	cmd := newCheckCmd()
	if err := cmd.Flags().Parse([]string{"--temperature", "0.7", "--effort", "high"}); err != nil {
		t.Fatalf("parsing --temperature: %v", err)
	}
	flag := cmd.Flags().Lookup("temperature")
	if flag == nil || flag.Deprecated == "" || !flag.Hidden {
		t.Fatalf("temperature flag = %+v, want a hidden, deprecated flag", flag)
	}
	if effort, err := cmd.Flags().GetString("effort"); err != nil || effort != "high" {
		t.Fatalf("effort = %q, %v; want high", effort, err)
	}
}

func TestCheckCmdStructuredOutputDefaultsToAuto(t *testing.T) {
	cmd := newCheckCmd()
	if got, err := cmd.Flags().GetString("structured-output"); err != nil || got != "auto" {
		t.Fatalf("structured-output default = %q, %v; want auto", got, err)
	}
	if err := cmd.Flags().Parse([]string{"--structured-output", "off"}); err != nil {
		t.Fatalf("parsing --structured-output: %v", err)
	}
	if got, _ := cmd.Flags().GetString("structured-output"); got != "off" {
		t.Fatalf("structured-output = %q, want off", got)
	}
}

// A second run of an unchanged spec with unchanged settings is served from
// the review cache: same verdict, no model call.
func TestRunCheck_ServesAnUnchangedReviewFromTheCache(t *testing.T) {
	setTestEnv(t)
	t.Setenv("SPECCRITIC_CACHE_DIR", t.TempDir())
	calls := setupMockAnthropicServerCounting(t, readFixture(t, "anthropic_response_bad.json"))
	specFile := specPath("bad_spec.md")

	flags := runCheckFlags()
	flags.noCache = false
	run := func() schema.Report {
		t.Helper()
		flags.out = filepath.Join(t.TempDir(), "out.json")
		if err := runCheck(specFile, flags); err != nil {
			var ee *exitErr
			if !asExitErr(err, &ee) || ee.code != 0 {
				t.Fatalf("runCheck: %v", err)
			}
		}
		return readJSONReport(t, flags.out)
	}

	first := run()
	if *calls != 1 || first.Meta.Cache == nil || first.Meta.Cache.Hit {
		t.Fatalf("first run: calls = %d cache = %+v, want one call and a stored review", *calls, first.Meta.Cache)
	}
	second := run()
	if *calls != 1 {
		t.Fatalf("calls = %d after the second run, want it served from the cache", *calls)
	}
	if second.Meta.Cache == nil || !second.Meta.Cache.Hit || second.Meta.Cache.Key != first.Meta.Cache.Key || second.Meta.Usage != nil {
		t.Fatalf("second run meta = %+v, want a cache hit with no usage", second.Meta)
	}
	if second.Summary != first.Summary || len(second.Issues) != len(first.Issues) {
		t.Fatalf("cached review differs: %+v vs %+v", second.Summary, first.Summary)
	}

	// Any setting that changes the review misses the cache.
	flags.strict = true
	if third := run(); *calls != 2 || third.Meta.Cache == nil || third.Meta.Cache.Hit {
		t.Fatalf("calls = %d cache = %+v, want a fresh review for a changed setting", *calls, third.Meta.Cache)
	}
	flags.strict = false
	flags.noCache = true
	if fourth := run(); *calls != 3 || fourth.Meta.Cache != nil {
		t.Fatalf("calls = %d cache = %+v, want --no-cache to call the model and leave the cache alone", *calls, fourth.Meta.Cache)
	}
}

// The CLI finds .speccritic/glossary.md above the spec, up to the repository
// root; --no-glossary turns it off and --glossary names another file.
func TestRunCheck_ProjectGlossary(t *testing.T) {
	repo := t.TempDir()
	for _, dir := range []string{".git", ".speccritic", filepath.Join("specs", "AHR-1-thing")} {
		if err := os.MkdirAll(filepath.Join(repo, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	glossaryPath := filepath.Join(repo, ".speccritic", "glossary.md")
	if err := os.WriteFile(glossaryPath, []byte("- **FOO**: the fraud observation operator\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	specFile := filepath.Join(repo, "specs", "AHR-1-thing", "SPEC.md")
	if err := os.WriteFile(specFile, []byte("# Spec\n\n## Requirements\n\nR1: The FOO adapter must store each event.\nR2: Each event must be kept for 7 days.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	run := func(t *testing.T, flags checkFlags) schema.Report {
		t.Helper()
		flags.preflight = true
		flags.preflightMode = "only"
		flags.out = filepath.Join(t.TempDir(), "out.json")
		if err := runCheck(specFile, flags); err != nil {
			var ee *exitErr
			if !asExitErr(err, &ee) || ee.code != 0 {
				t.Fatalf("runCheck: %v", err)
			}
		}
		return readJSONReport(t, flags.out)
	}
	fooFlagged := func(r schema.Report) bool {
		for _, issue := range r.Issues {
			for _, tag := range issue.Tags {
				if tag == "term:FOO" {
					return true
				}
			}
		}
		return false
	}

	t.Run("found automatically", func(t *testing.T) {
		r := run(t, runCheckFlags())
		if r.Input.Glossary != glossaryPath || fooFlagged(r) {
			t.Fatalf("glossary = %q, FOO flagged = %v; want the project glossary used", r.Input.Glossary, fooFlagged(r))
		}
	})
	t.Run("--no-glossary", func(t *testing.T) {
		flags := runCheckFlags()
		flags.noGlossary = true
		r := run(t, flags)
		if r.Input.Glossary != "" || !fooFlagged(r) {
			t.Fatalf("glossary = %q, FOO flagged = %v; want no glossary", r.Input.Glossary, fooFlagged(r))
		}
	})
	t.Run("--glossary names a missing file", func(t *testing.T) {
		flags := runCheckFlags()
		flags.glossary = filepath.Join(repo, "nope.md")
		err := runCheck(specFile, flags)
		var ee *exitErr
		if !asExitErr(err, &ee) || ee.code != 3 {
			t.Fatalf("err = %v, want exit 3", err)
		}
	})
}
