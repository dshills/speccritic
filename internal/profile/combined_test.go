package profile

import (
	"slices"
	"strings"
	"testing"
)

func TestPlanSections(t *testing.T) {
	cases := map[string]struct {
		doc  []string
		want []LineRange
	}{
		"plan to the end": {
			doc:  []string{"# Spec", "## Requirements", "R1 x", "## Plan", "1. step", "### Tests", "go test"},
			want: []LineRange{{4, 7}},
		},
		"plan before another section": {
			doc:  []string{"# Spec", "## 4. Plan", "step", "## Gate disposition", "accepted"},
			want: []LineRange{{2, 3}},
		},
		"implementation plan, bold heading": {
			doc:  []string{"## Requirements", "R1", "## **Implementation Plan**", "step"},
			want: []LineRange{{3, 4}},
		},
		"heading inside a code fence is not a section": {
			doc:  []string{"## Requirements", "```", "## Plan", "```", "R1"},
			want: nil,
		},
		"a plan subsection ends at a sibling": {
			doc:  []string{"## Delivery", "### Plan", "step", "### Rollout", "text"},
			want: []LineRange{{2, 3}},
		},
		"a longer fence is not closed by a shorter one": {
			doc:  []string{"## Requirements", "````md", "```", "## Plan", "````", "## Plan", "step"},
			want: []LineRange{{6, 7}},
		},
		"an indented heading is code, not a section": {
			doc:  []string{"## Requirements", "    ## Plan", "R1 stays", "## Plan", "step"},
			want: []LineRange{{4, 5}},
		},
		"a heading may be indented up to three spaces": {
			doc:  []string{"## Requirements", "   ## Plan", "step"},
			want: []LineRange{{2, 3}},
		},
		"a setext heading ends the plan": {
			doc:  []string{"## Plan", "step", "", "Requirements", "------------", "R1 stays"},
			want: []LineRange{{1, 3}},
		},
		"a setext plan heading": {
			doc:  []string{"Requirements", "============", "R1", "", "Plan", "----", "step"},
			want: []LineRange{{5, 7}},
		},
		"a dash line after a blank is a rule, not a heading": {
			doc:  []string{"## Plan", "step", "", "---", "more step"},
			want: []LineRange{{1, 5}},
		},
		"indented code above dashes is not a setext heading": {
			doc:  []string{"## Requirements", "    Plan", "----", "R1 stays"},
			want: nil,
		},
		"a hash glued to the title is part of it": {
			doc:  []string{"## Plan#", "step", "## Plan ##", "step"},
			want: []LineRange{{3, 4}},
		},
		"a setext heading over two lines is one title": {
			doc:  []string{"## Requirements", "Release", "Plan", "----", "R1 stays"},
			want: nil,
		},
		"an empty heading ends the plan": {
			doc:  []string{"## Plan", "step", "##", "R1 stays"},
			want: []LineRange{{1, 2}},
		},
		"a quoted line above dashes is not a setext heading": {
			doc:  []string{"## Plan", "step", "", "> Note", "---", "more step"},
			want: []LineRange{{1, 6}},
		},
		"no plan": {
			doc:  []string{"## Requirements", "R1", "## Planning constraints", "x"},
			want: nil,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := PlanSections(tc.doc); !slices.Equal(got, tc.want) {
				t.Errorf("PlanSections = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCombinedProfile(t *testing.T) {
	p, err := Get("combined")
	if err != nil {
		t.Fatal(err)
	}
	if !p.CombinedFormat || p.Name != "combined" {
		t.Fatalf("profile = %+v", p)
	}
	rules := p.FormatRulesForPrompt()
	for _, want := range []string{"Profile: combined", "Do not report SCOPE_LEAK for implementation detail inside the plan section", "outside the plan section", "Every requirement must be verifiable"} {
		if !strings.Contains(rules, want) {
			t.Errorf("rules lack %q:\n%s", want, rules)
		}
	}
	general, _ := Get("general")
	if strings.Contains(general.FormatRulesForPrompt(), "Document format") {
		t.Error("the general profile carries the combined-format rules")
	}
	if !slices.Contains(Names(), "combined") {
		t.Errorf("Names() = %v", Names())
	}
}
