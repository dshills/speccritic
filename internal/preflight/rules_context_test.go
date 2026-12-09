package preflight

import (
	"strings"
	"testing"

	"github.com/dshills/speccritic/internal/schema"
	"github.com/dshills/speccritic/internal/spec"
)

func TestAcronymRuleAllowsCommonTechnicalTerms(t *testing.T) {
	result := runBuiltin(t, "SPEC.md", "The API returns JSON to the UI over HTTP.")
	if findIssue(result.Issues, "PREFLIGHT-ACRONYM-001") != nil {
		t.Fatalf("common acronym was flagged: %#v", result.Issues)
	}
}

func TestAcronymRuleDetectsUndefinedAcronym(t *testing.T) {
	result := runBuiltin(t, "SPEC.md", "The FOO adapter must run.")
	requireIssue(t, result.Issues, "PREFLIGHT-ACRONYM-001", schema.SeverityWarn, 1)
}

func TestAcronymRuleHonorsParentheticalDefinition(t *testing.T) {
	result := runBuiltin(t, "SPEC.md", "The Fraud Observation Operator (FOO) must run.\nFOO emits events.")
	if findIssue(result.Issues, "PREFLIGHT-ACRONYM-001") != nil {
		t.Fatalf("defined acronym was flagged: %#v", result.Issues)
	}
}

func TestAcronymRuleHonorsGlossaryDefinition(t *testing.T) {
	result := runBuiltin(t, "SPEC.md", "## Glossary\nFOO: Fraud Observation Operator\n## Requirements\nFOO emits events.")
	if findIssue(result.Issues, "PREFLIGHT-ACRONYM-001") != nil {
		t.Fatalf("glossary acronym was flagged: %#v", result.Issues)
	}
}

func TestMeasurableRuleDetectsMissingValue(t *testing.T) {
	result := runBuiltin(t, "SPEC.md", "The API timeout must be configurable.")
	requireIssue(t, result.Issues, "PREFLIGHT-MEASURABLE-001", schema.SeverityWarn, 1)
}

func TestMeasurableRuleAllowsConcreteValue(t *testing.T) {
	result := runBuiltin(t, "SPEC.md", "The API timeout must be 5 seconds.")
	if findIssue(result.Issues, "PREFLIGHT-MEASURABLE-001") != nil {
		t.Fatalf("concrete measurable value was flagged: %#v", result.Issues)
	}
}

func TestMeasurableRuleIgnoresUnrelatedNumber(t *testing.T) {
	result := runBuiltin(t, "SPEC.md", "The system has 2 APIs, but latency must be fast.")
	requireIssue(t, result.Issues, "PREFLIGHT-MEASURABLE-001", schema.SeverityWarn, 1)
}

func TestMeasurableRuleAllowsNearbyLeadingValue(t *testing.T) {
	result := runBuiltin(t, "SPEC.md", "P99 200ms latency is required.")
	if findIssue(result.Issues, "PREFLIGHT-MEASURABLE-001") != nil {
		t.Fatalf("nearby leading measurable value was flagged: %#v", result.Issues)
	}
}

func TestMeasurableRuleAllowsPercentage(t *testing.T) {
	result := runBuiltin(t, "SPEC.md", "Availability must be 99.9%.")
	if findIssue(result.Issues, "PREFLIGHT-MEASURABLE-001") != nil {
		t.Fatalf("percentage measurable value was flagged: %#v", result.Issues)
	}
}

func TestAcronymRuleOnlyReportsFirstUndefinedUse(t *testing.T) {
	result, err := Run(spec.New("SPEC.md", "FOO starts.\nFOO stops."), Config{Enabled: true, Profile: "general"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	count := 0
	for _, issue := range result.Issues {
		if issue.ID == "PREFLIGHT-ACRONYM-001" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("acronym issue count = %d, want 1", count)
	}
}

// Terms defined in a project glossary count as defined, including acronyms
// inside a longer term such as "AHR-NNN".
func TestAcronymRuleHonorsDefinedTerms(t *testing.T) {
	text := "AHR stores each RFID tag.\nAHR-610 added the WBC column.\nThe FOO adapter must run."
	result, err := Run(spec.New("SPEC.md", text), Config{Enabled: true, Profile: "general", DefinedTerms: []string{"AHR-NNN", "RFID", "WBC"}})
	if err != nil {
		t.Fatal(err)
	}
	var flagged []string
	for _, issue := range result.Issues {
		if issue.ID == "PREFLIGHT-ACRONYM-001" {
			flagged = append(flagged, issue.Tags...)
		}
	}
	joined := strings.Join(flagged, " ")
	for _, defined := range []string{"term:AHR", "term:RFID", "term:WBC"} {
		if strings.Contains(joined, defined) {
			t.Errorf("defined term flagged: %v", flagged)
		}
	}
	if !strings.Contains(joined, "term:FOO") {
		t.Errorf("undefined FOO was not flagged: %v", flagged)
	}
}

// Requirement and acceptance-criterion ids, and ticket keys, are identifiers
// when the spec uses them as a series: the same prefix with at least two
// numbers.
func TestAcronymRuleIgnoresIdentifierSeries(t *testing.T) {
	text := "R1 and R12 cover it. AC1 and AC3 check R1. D5 and D6 record decisions. See R5.1, tickets JIRA-610 and JIRA-611, and reports FB-000056 and FB-000057."
	result := runBuiltin(t, "SPEC.md", text)
	if issue := findIssue(result.Issues, "PREFLIGHT-ACRONYM-001"); issue != nil {
		t.Fatalf("identifier flagged as an acronym: %v", issue.Tags)
	}
}

// A token with digits that the spec does not use as a series, such as
// SHA256 or a lone FB-000056, is checked like any other acronym.
func TestAcronymRuleChecksLoneDigitTokens(t *testing.T) {
	var flagged []string
	for _, issue := range runBuiltin(t, "SPEC.md", "Files are hashed with SHA256.\nSee report FB-000056.").Issues {
		if issue.ID == "PREFLIGHT-ACRONYM-001" {
			flagged = append(flagged, issue.Tags...)
		}
	}
	joined := " " + strings.Join(flagged, " ") + " "
	if !strings.Contains(joined, " term:SHA256 ") || !strings.Contains(joined, " term:FB ") {
		t.Fatalf("flagged = %v, want SHA256 and FB reported", flagged)
	}
}

// An escaped backtick is literal text, not the start of a code span.
func TestAcronymRuleEscapedBacktick(t *testing.T) {
	var flagged []string
	for _, issue := range runBuiltin(t, "SPEC.md", "Write \\` before FOO.\nThen \\` after BAR.").Issues {
		if issue.ID == "PREFLIGHT-ACRONYM-001" {
			flagged = append(flagged, issue.Tags...)
		}
	}
	joined := " " + strings.Join(flagged, " ") + " "
	if !strings.Contains(joined, " term:FOO ") || !strings.Contains(joined, " term:BAR ") {
		t.Fatalf("flagged = %v, want FOO and BAR reported", flagged)
	}
}

// Code is not prose to define: capitals inside `inline code` or a fenced
// block, and capitalized file names, are not undefined acronyms.
func TestAcronymRuleIgnoresCodeAndFileNames(t *testing.T) {
	text := strings.Join([]string{
		"The query uses `CASE WHEN x IS NULL THEN 0 END` and `CURDATE()`.",
		"See CLAUDE.md and `README.md`.",
		"```sql",
		"SELECT COALESCE(a, b) FROM pigs;",
		"```",
		"The FOO adapter runs.",
	}, "\n")
	result := runBuiltin(t, "SPEC.md", text)
	var flagged []string
	for _, issue := range result.Issues {
		if issue.ID == "PREFLIGHT-ACRONYM-001" {
			flagged = append(flagged, issue.Tags...)
		}
	}
	joined := strings.Join(flagged, " ")
	for _, code := range []string{"CASE", "WHEN", "NULL", "THEN", "CURDATE", "CLAUDE", "README", "SELECT", "COALESCE", "FROM"} {
		if strings.Contains(joined, "term:"+code+" ") || strings.HasSuffix(joined, "term:"+code) {
			t.Errorf("code token %s flagged: %v", code, flagged)
		}
	}
	if !strings.Contains(joined, "term:FOO") {
		t.Errorf("prose acronym FOO not flagged: %v", flagged)
	}
}

// An inline code span can continue onto the next lines of its paragraph.
func TestAcronymRuleIgnoresCodeSpanningLines(t *testing.T) {
	text := "Built on `CASE WHEN NOT x AND\nb > c THEN d ELSE e +\nINTERVAL 35 DAY END`. The FOO runs.\n\nA new paragraph about BAR."
	result := runBuiltin(t, "SPEC.md", text)
	var flagged []string
	for _, issue := range result.Issues {
		if issue.ID == "PREFLIGHT-ACRONYM-001" {
			flagged = append(flagged, issue.Tags...)
		}
	}
	joined := " " + strings.Join(flagged, " ") + " "
	for _, code := range []string{"CASE", "WHEN", "THEN", "ELSE", "INTERVAL", "DAY", "END"} {
		if strings.Contains(joined, " term:"+code+" ") {
			t.Errorf("code token %s flagged: %v", code, flagged)
		}
	}
	if !strings.Contains(joined, " term:FOO ") || !strings.Contains(joined, " term:BAR ") {
		t.Errorf("prose acronyms not flagged: %v", flagged)
	}
}

// Code spans follow CommonMark: a run of backticks closes only at a run of
// the same length, and an unmatched backtick is literal text that hides
// nothing after it.
func TestAcronymRuleCodeSpanRuns(t *testing.T) {
	flaggedTerms := func(text string) string {
		var flagged []string
		for _, issue := range runBuiltin(t, "SPEC.md", text).Issues {
			if issue.ID == "PREFLIGHT-ACRONYM-001" {
				flagged = append(flagged, issue.Tags...)
			}
		}
		return " " + strings.Join(flagged, " ") + " "
	}
	if got := flaggedTerms("Use ``CASE WHEN `x` THEN`` here."); strings.Contains(got, " term:CASE ") || strings.Contains(got, " term:THEN ") {
		t.Errorf("double-backtick span not masked: %s", got)
	}
	if got := flaggedTerms("A stray ` backtick, then the FOO runs."); !strings.Contains(got, " term:FOO ") {
		t.Errorf("an unmatched backtick hid later prose: %s", got)
	}
}

// A code span cannot cross from one Markdown block into the next: an
// unmatched backtick in a heading does not hide prose below it.
func TestAcronymRuleCodeSpansStayInTheirBlock(t *testing.T) {
	var flagged []string
	for _, issue := range runBuiltin(t, "SPEC.md", "# Heading `\nThe FOO service uses `value`.\n- item `\n- the BAR item ` here").Issues {
		if issue.ID == "PREFLIGHT-ACRONYM-001" {
			flagged = append(flagged, issue.Tags...)
		}
	}
	joined := " " + strings.Join(flagged, " ") + " "
	if !strings.Contains(joined, " term:FOO ") {
		t.Fatalf("flagged = %v, want FOO reported", flagged)
	}
}

// A code span continues across the lines of a block quote's paragraph.
func TestAcronymRuleCodeSpanInBlockQuote(t *testing.T) {
	if issue := findIssue(runBuiltin(t, "SPEC.md", "> Use `CASE\n> WHEN FOO`.").Issues, "PREFLIGHT-ACRONYM-001"); issue != nil {
		t.Fatalf("code inside a quoted span flagged: %v", issue.Tags)
	}
}
