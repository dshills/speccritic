package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/dshills/speccritic/internal/llm"
	"github.com/dshills/speccritic/internal/schema"
)

// combinedSpec has requirements on lines 3-4 and a plan section on lines
// 6-8.
const combinedSpec = "# Ticket\n## Requirements\nR1: Records are stored in the PostgreSQL table animals.\nR2: The list shows every animal.\n## Plan\n1. Add a query in internal/store/animals.go.\n2. Render the list in AnimalList.tsx.\n3. Run go test ./...\n"

const combinedResponse = `{"issues":[
 {"id":"ISSUE-0001","severity":"WARN","category":"SCOPE_LEAK","title":"Plan names files","description":"d","evidence":[{"line_start":6,"line_end":7,"quote":"internal/store/animals.go"}],"impact":"i","recommendation":"r","blocking":false,"tags":[]},
 {"id":"ISSUE-0002","severity":"WARN","category":"SCOPE_LEAK","title":"Requirement names the table","description":"d","evidence":[{"line_start":3,"line_end":3,"quote":"PostgreSQL table animals"}],"impact":"i","recommendation":"r","blocking":false,"tags":[]},
 {"id":"ISSUE-0003","severity":"WARN","category":"AMBIGUOUS_BEHAVIOR","title":"Step 2 is vague","description":"d","evidence":[{"line_start":7,"line_end":7,"quote":"Render the list"}],"impact":"i","recommendation":"r","blocking":false,"tags":[]}
],"questions":[],"patches":[]}`

func combinedRequest(profileName string) CheckRequest {
	return CheckRequest{
		Version: "test", SpecName: "SPEC.md", SpecText: combinedSpec, Profile: profileName,
		SeverityThreshold: "info", MaxTokens: 1000, Verify: VerifyOff, Source: SourceWeb,
	}
}

func issueIDsByTitle(report *schema.Report) []string {
	var titles []string
	for _, issue := range report.Issues {
		titles = append(titles, issue.Title)
	}
	return titles
}

// In a combined document, SCOPE_LEAK inside the plan section is the format:
// it is left out and counted. SCOPE_LEAK in the requirements, and other
// findings in the plan, stay.
func TestCheckerCombinedProfileSuppressesPlanScopeLeak(t *testing.T) {
	t.Setenv("SPECCRITIC_LLM_PROVIDER", "fake")
	t.Setenv("SPECCRITIC_LLM_MODEL", "model")
	provider := &fakeProvider{content: combinedResponse}
	checker := &Checker{NewProvider: func(string) (llm.Provider, error) { return provider, nil }}

	result, err := checker.Check(context.Background(), combinedRequest("combined"))
	if err != nil {
		t.Fatalf("Check returned error: %v", err)
	}
	titles := strings.Join(issueIDsByTitle(result.Report), " | ")
	if strings.Contains(titles, "Plan names files") || !strings.Contains(titles, "Requirement names the table") || !strings.Contains(titles, "Step 2 is vague") {
		t.Fatalf("issues = %s, want only the plan SCOPE_LEAK left out", titles)
	}
	if result.Report.Meta.SuppressedFindings != 1 || result.Report.Summary.WarnCount != 2 || result.Report.Summary.Score != 86 {
		t.Errorf("suppressed = %d warn = %d score = %d, want 1, 2 and 86", result.Report.Meta.SuppressedFindings, result.Report.Summary.WarnCount, result.Report.Summary.Score)
	}
	if !strings.Contains(provider.reqs[0].SystemPrompt, "Do not report SCOPE_LEAK for implementation detail inside the plan section") {
		t.Error("the combined-format rules are not in the system prompt")
	}
}

func TestCheckerGeneralProfileKeepsPlanScopeLeak(t *testing.T) {
	t.Setenv("SPECCRITIC_LLM_PROVIDER", "fake")
	t.Setenv("SPECCRITIC_LLM_MODEL", "model")
	provider := &fakeProvider{content: combinedResponse}
	checker := &Checker{NewProvider: func(string) (llm.Provider, error) { return provider, nil }}

	result, err := checker.Check(context.Background(), combinedRequest("general"))
	if err != nil {
		t.Fatalf("Check returned error: %v", err)
	}
	if len(result.Report.Issues) != 3 || result.Report.Meta.SuppressedFindings != 0 {
		t.Fatalf("issues = %v suppressed = %d, want all three kept", issueIDsByTitle(result.Report), result.Report.Meta.SuppressedFindings)
	}
}

// A project glossary defines terms for preflight and the model, and the
// report names it.
func TestCheckerUsesTheProjectGlossary(t *testing.T) {
	t.Setenv("SPECCRITIC_LLM_PROVIDER", "fake")
	t.Setenv("SPECCRITIC_LLM_MODEL", "model")
	provider := &fakeProvider{content: `{"issues":[],"questions":[],"patches":[]}`}
	checker := &Checker{NewProvider: func(string) (llm.Provider, error) { return provider, nil }}

	req := combinedRequest("general")
	req.SpecText = completeSpecWithRequirement("R1: AHR reads each RFID tag and the FOO adapter stores it.\nR2: Each tag is read once.")
	req.Preflight = true
	req.PreflightMode = "warn"
	req.GlossaryText = "- **AHR**: Animal Health Record\n- **RFID** (also: tag): radio-frequency identification\n"
	req.GlossaryName = "glossary.md"

	result, err := checker.Check(context.Background(), req)
	if err != nil {
		t.Fatalf("Check returned error: %v", err)
	}
	var acronyms []string
	for _, issue := range result.Report.Issues {
		for _, tag := range issue.Tags {
			if strings.HasPrefix(tag, "term:") {
				acronyms = append(acronyms, tag)
			}
		}
	}
	joined := strings.Join(acronyms, " ")
	if strings.Contains(joined, "term:AHR") || strings.Contains(joined, "term:RFID") || !strings.Contains(joined, "term:FOO") {
		t.Errorf("acronym findings = %v, want only FOO", acronyms)
	}
	if !strings.Contains(provider.reqs[0].UserPromptCachedPrefix, "<project_glossary file=\"glossary.md\">") {
		t.Error("the glossary is not in the shared prompt prefix")
	}
	if result.Report.Input.Glossary != "glossary.md" {
		t.Errorf("input.glossary = %q", result.Report.Input.Glossary)
	}
}

func TestCheckerRejectsGlossaryPathForWebChecks(t *testing.T) {
	req := combinedRequest("general")
	req.GlossaryPath = "/etc/passwd"
	_, err := (&Checker{NewProvider: func(string) (llm.Provider, error) { return nil, errors.New("unused") }}).Check(context.Background(), req)
	var appErr *Error
	if !errors.As(err, &appErr) || appErr.Kind != ErrorInput || !strings.Contains(err.Error(), "GlossaryPath") {
		t.Fatalf("error = %v, want an input error", err)
	}
}
