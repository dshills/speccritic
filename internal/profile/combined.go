package profile

import (
	"regexp"
	"strings"

	"github.com/dshills/speccritic/internal/spec"
)

// combined is the profile for a document that holds both a specification
// and its implementation plan, under a "Plan" heading. It reviews like
// general, but the plan section may name files, functions and mechanisms
// without that being reported as SCOPE_LEAK: a plan is meant to.
func combined() *Profile {
	p := general()
	p.Name = "combined"
	p.CombinedFormat = true
	return p
}

// combinedFormatRules tells the model how to read a combined document.
const combinedFormatRules = `Document format: this document combines a specification and its implementation plan. The section headed "Plan" (or "Implementation plan"), with its subsections, is the plan: steps, tests and gates that may name files, functions, packages and mechanisms.
- Do not report SCOPE_LEAK for implementation detail inside the plan section. A plan is meant to describe implementation.
- Do report SCOPE_LEAK for implementation detail in the requirements, outside the plan section.
- Do report a plan step that contradicts a requirement, or that does work no requirement asks for, under its usual category.`

// headingRe matches a Markdown ATX heading, indented by at most three spaces
// (four make it indented code), and captures its level and text.
var headingRe = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*?))?(?:[ \t]+#+)?[ \t]*$`)

// setextUnderlineRe matches the line under a setext heading: = for level 1,
// - for level 2.
var setextUnderlineRe = regexp.MustCompile(`^ {0,3}(=+|-+)[ \t]*$`)

// listItemRe matches the start of a list item, which cannot be the text of a
// setext heading.
var listItemRe = regexp.MustCompile(`^ {0,3}([-*+]|[0-9]{1,9}[.)])([ \t]|$)`)

// heading is one Markdown heading: its 0-based line, level and text.
type heading struct {
	line, level int
	text        string
}

// headings returns the ATX and setext headings of lines, in order, outside
// fenced code blocks.
func headings(lines []string, fenced []bool) []heading {
	var out []heading
	for i, line := range lines {
		if fenced[i] {
			continue
		}
		if m := headingRe.FindStringSubmatch(strings.TrimRight(line, " \t\r")); m != nil {
			out = append(out, heading{line: i, level: len(m[1]), text: m[2]})
			continue
		}
		m := setextUnderlineRe.FindStringSubmatch(line)
		if m == nil || i == 0 || fenced[i-1] {
			continue
		}
		prev := lines[i-1]
		if !isParagraphLine(prev) || isIndentedCode(prev) {
			continue
		}
		level := 2
		if m[1][0] == '=' {
			level = 1
		}
		// The heading's text is the whole paragraph above the underline, which
		// may span several lines: "Release" and "Plan" make "Release Plan".
		first := i - 1
		for first > 0 && !fenced[first-1] && isParagraphLine(lines[first-1]) {
			first--
		}
		parts := make([]string, 0, i-first)
		for _, l := range lines[first:i] {
			parts = append(parts, strings.TrimSpace(l))
		}
		out = append(out, heading{line: first, level: level, text: strings.Join(parts, " ")})
	}
	return out
}

// isParagraphLine reports whether line can continue a paragraph upward: not
// blank, and not a heading, list item, block quote or setext underline.
func isParagraphLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return trimmed != "" && !headingRe.MatchString(line) && !listItemRe.MatchString(line) &&
		!strings.HasPrefix(trimmed, ">") && !setextUnderlineRe.MatchString(line)
}

// isIndentedCode reports whether line is indented by four or more columns,
// which makes it indented code rather than paragraph text.
func isIndentedCode(line string) bool {
	cols := 0
	for _, r := range line {
		switch r {
		case ' ':
			cols++
		case '\t':
			cols += 4 - cols%4
		default:
			return cols >= 4
		}
		if cols >= 4 {
			return true
		}
	}
	return false
}

// headingNumberRe strips a leading section number such as "4." or "2.1".
var headingNumberRe = regexp.MustCompile(`^\d+(\.\d+)*\.?\s+`)

// LineRange is an inclusive range of 1-based line numbers.
type LineRange struct{ Start, End int }

// PlanSections returns the line ranges of every plan section in lines: a
// heading whose text is "Plan" or "Implementation plan", optionally
// numbered, through the line before the next heading of the same or a higher
// level. ATX (#) and setext (underlined) headings count; headings inside
// fenced code blocks and indented code do not.
func PlanSections(lines []string) []LineRange {
	var ranges []LineRange
	open := -1 // index into ranges of the plan section being read
	openLevel := 0
	for _, h := range headings(lines, spec.FencedLines(lines)) {
		if open >= 0 && h.level <= openLevel {
			ranges[open].End = h.line // the line before this heading, 1-based
			open = -1
		}
		if open < 0 && isPlanHeading(h.text) {
			ranges = append(ranges, LineRange{Start: h.line + 1, End: len(lines)})
			open, openLevel = len(ranges)-1, h.level
		}
	}
	return ranges
}

func isPlanHeading(text string) bool {
	text = strings.ToLower(strings.TrimSpace(headingNumberRe.ReplaceAllString(strings.TrimSpace(text), "")))
	text = strings.Trim(text, "*_` :")
	return text == "plan" || text == "implementation plan"
}
