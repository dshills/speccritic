package preflight

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/dshills/speccritic/internal/schema"
	"github.com/dshills/speccritic/internal/spec"
)

var (
	acronymRe       = regexp.MustCompile(`\b[A-Z][A-Z0-9]{1,}\b`)
	parentheticalRe = regexp.MustCompile(`\(([A-Z][A-Z0-9]{1,})\)`)
	// identifierRe matches a token that is a few capitals followed only by
	// digits, such as a requirement id (R1, AC12, D6). Whether it is an
	// identifier or an acronym like SHA256 depends on the spec; see
	// identifierSeries.
	identifierRe = regexp.MustCompile(`^([A-Z]{1,4})([0-9]+)$`)
	// keyedIDTokenRe finds keyed identifiers such as AHR-610 or FB-000056.
	keyedIDTokenRe = regexp.MustCompile(`\b([A-Z][A-Z0-9]*)-([0-9]+)\b`)
	// fileExtensionRe matches what follows a capitalized file name such as
	// README.md or CLAUDE.md: the token is a name, not an acronym.
	fileExtensionRe = regexp.MustCompile(`^\.[a-z][a-z0-9]{0,5}\b`)
	// keyedIDRe matches what follows the prefix of a keyed identifier such as
	// AHR-610 or FB-000056: a hyphen and digits.
	keyedIDRe          = regexp.MustCompile(`^-[0-9]`)
	measurableValueRe  = regexp.MustCompile(`(?i)(\b\d+(\.\d+)?\s*(ns|us|µs|ms|s|sec|secs|second|seconds|min|mins|minute|minutes|hour|hours|day|days|kb|mb|gb|kib|mib|gib|bytes?|percent|rps|qps|requests?|queries|cores?)\b|\b\d+(\.\d+)?\s*%|\bP\d+[DT][A-Z0-9]+\b|\b(at least|at most|no more than|less than|greater than|exactly)\s+\d+(\.\d+)?)`)
	measurablePatterns = compileWordishPatterns([]string{"latency", "throughput", "availability", "retry", "timeout", "retention", "rate limit", "file size"})
)

var allowedAcronyms = map[string]bool{
	"API": true, "ARIA": true, "CLI": true, "CPU": true, "CSRF": true, "CSS": true, "CSV": true, "DNS": true,
	"HTML": true, "HTTP": true, "HTTPS": true, "ID": true, "IP": true, "JSON": true,
	"KB": true, "MB": true, "GB": true, "TB": true,
	"LLM": true, "SQL": true, "UI": true, "URL": true, "UTF": true, "UUID": true,
	"XML": true, "TCP": true, "UDP": true, "TLS": true, "RAM": true, "SSH": true,
	"UTC": true, "SDK": true, "JWT": true, "CORS": true, "CRUD": true, "AI": true,
	"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true, "HTMX": true, "TTL": true,
	"AS": true, "DB": true, "IF": true, "IN": true, "OR": true, "OS": true, "TO": true,
	"MUST": true, "SHALL": true, "SHOULD": true, "MAY": true,
	"CRITICAL": true, "WARN": true, "INFO": true, "INVALID": true, "SPEC": true,
	"PREFLIGHT": true, "STRUCTURE": true, "VAGUE": true, "GROUP": true, "TBD": true, "TODO": true, "FIXME": true,
}

func contextRules() []Rule {
	return []Rule{undefinedAcronymRule(), measurableCriteriaRule()}
}

func undefinedAcronymRule() Rule {
	return Rule{
		ID:             "PREFLIGHT-ACRONYM-001",
		Group:          "acronym",
		Title:          "Acronym is used without definition",
		Description:    "The spec uses an acronym that is not defined locally.",
		Severity:       schema.SeverityWarn,
		Category:       schema.CategoryTerminologyInconsistent,
		Impact:         "Readers may interpret the acronym differently.",
		Recommendation: "Define the acronym on first use or add it to a glossary.",
		Tags:           []string{"acronym"},
		Matcher: MatcherFunc(func(doc Document, _ Rule, cfg Config) []Finding {
			defined := collectDefinedAcronyms(doc.Lines)
			for _, term := range cfg.DefinedTerms {
				for _, token := range acronymRe.FindAllString(term, -1) {
					defined[token] = true
				}
			}
			seen := make(map[string]bool)
			var findings []Finding
			fenced := spec.FencedLines(doc.Lines)
			proseLines := maskCode(doc.Lines, fenced)
			series := identifierSeries(proseLines, fenced)
			for i, line := range doc.Lines {
				if fenced[i] {
					continue
				}
				prose := proseLines[i]
				for _, loc := range acronymRe.FindAllStringIndex(prose, -1) {
					token := prose[loc[0]:loc[1]]
					if allowedAcronyms[token] || defined[token] || seen[token] || isSeriesIdentifier(token, prose[loc[1]:], series) || fileExtensionRe.MatchString(prose[loc[1]:]) {
						continue
					}
					seen[token] = true
					findings = append(findings, Finding{
						LineStart: i + 1,
						Quote:     strings.TrimSpace(line),
						Tags:      []string{"acronym", "term:" + token},
					})
				}
			}
			return findings
		}),
	}
}

func measurableCriteriaRule() Rule {
	return Rule{
		ID:             "PREFLIGHT-MEASURABLE-001",
		Group:          "measurable",
		Title:          "Measurable requirement lacks concrete criteria",
		Description:    "The spec mentions a measurable domain without a concrete value or enum.",
		Severity:       schema.SeverityWarn,
		Category:       schema.CategoryNonTestableRequirement,
		Impact:         "No objective acceptance test can verify the requirement.",
		Recommendation: "Add a number, duration, percentage, size, or explicit enum for the measurable requirement.",
		Tags:           []string{"measurable"},
		Matcher: MatcherFunc(func(doc Document, _ Rule, _ Config) []Finding {
			var findings []Finding
			for i, line := range doc.Lines {
				lowerLine := strings.ToLower(line)
				for _, pattern := range measurablePatterns {
					if pattern.match(line, lowerLine) {
						if hasMeasurableValueNearTerm(line, pattern.pattern) {
							continue
						}
						findings = append(findings, Finding{
							LineStart: i + 1,
							Quote:     strings.TrimSpace(line),
							Tags:      []string{"measurable", "term:" + pattern.term},
						})
						break
					}
				}
			}
			return findings
		}),
	}
}

func hasMeasurableValueNearTerm(line string, pattern *regexp.Regexp) bool {
	for _, loc := range pattern.FindAllStringIndex(line, -1) {
		start := loc[0] - 10
		if start < 0 {
			start = 0
		}
		end := loc[1] + 120
		if end > len(line) {
			end = len(line)
		}
		start = nearestRuneStart(line, start, -1)
		end = nearestRuneStart(line, end, 1)
		if measurableValueRe.MatchString(line[start:end]) {
			return true
		}
	}
	return false
}

func nearestRuneStart(s string, index, direction int) int {
	if index <= 0 {
		return 0
	}
	if index >= len(s) {
		return len(s)
	}
	for index > 0 && index < len(s) && !utf8.RuneStart(s[index]) {
		index += direction
	}
	if index < 0 {
		return 0
	}
	if index > len(s) {
		return len(s)
	}
	return index
}

// identifierSeries returns the prefixes the spec uses as identifier series:
// a prefix that appears with at least two different numbers, as R1 and R2,
// or AHR-610 and AHR-611. A prefix seen with one number, such as SHA256 or a
// lone FB-000056, is not a series and is checked like any acronym.
func identifierSeries(lines []string, fenced []bool) map[string]bool {
	numbers := make(map[string]map[string]bool)
	add := func(prefix, number string) {
		if numbers[prefix] == nil {
			numbers[prefix] = make(map[string]bool)
		}
		numbers[prefix][strings.TrimLeft(number, "0")] = true
	}
	for i, line := range lines {
		if fenced[i] {
			continue
		}
		for _, token := range acronymRe.FindAllString(line, -1) {
			if m := identifierRe.FindStringSubmatch(token); m != nil {
				add(m[1], m[2])
			}
		}
		for _, m := range keyedIDTokenRe.FindAllStringSubmatch(line, -1) {
			add(m[1]+"-", m[2])
		}
	}
	series := make(map[string]bool)
	for prefix, nums := range numbers {
		if len(nums) >= 2 {
			series[prefix] = true
		}
	}
	return series
}

// isSeriesIdentifier reports whether token, followed by after on its line,
// is a member of an identifier series: R1 when the spec also has R2, or the
// AHR of AHR-610 when it also has AHR-611.
func isSeriesIdentifier(token, after string, series map[string]bool) bool {
	if m := identifierRe.FindStringSubmatch(token); m != nil && series[m[1]] {
		return true
	}
	return keyedIDRe.MatchString(after) && series[token+"-"]
}

// maskCode returns lines with every inline code span blanked out, keeping
// byte offsets, so code such as `CASE WHEN` or `CURDATE()` is not read as
// prose. Spans are found a paragraph at a time, since one may continue onto
// the next line of its paragraph. Fenced lines are returned unchanged; the
// caller skips them.
func maskCode(lines []string, fenced []bool) []string {
	out := make([]string, len(lines))
	for i := 0; i < len(lines); {
		if fenced[i] || strings.TrimSpace(lines[i]) == "" {
			out[i] = lines[i]
			i++
			continue
		}
		// A paragraph ends at a blank line, a fence, or the start of another
		// block; a heading is a block of its own.
		j := i + 1
		switch {
		case atxHeadingRe.MatchString(lines[i]):
		case isQuoteLine(lines[i]):
			// A block quote's paragraph runs over its following quoted lines.
			for j < len(lines) && !fenced[j] && isQuoteLine(lines[j]) && strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[j]), ">")) != "" {
				j++
			}
		default:
			for j < len(lines) && !fenced[j] && strings.TrimSpace(lines[j]) != "" && !startsBlock(lines[j]) {
				j++
			}
		}
		masked := strings.Split(maskCodeSpans(strings.Join(lines[i:j], "\n")), "\n")
		copy(out[i:j], masked)
		i = j
	}
	return out
}

// escaped reports whether b[i] is preceded by an odd number of backslashes.
func escaped(b []byte, i int) bool {
	n := 0
	for j := i - 1; j >= 0 && b[j] == '\\'; j-- {
		n++
	}
	return n%2 == 1
}

var (
	atxHeadingRe = regexp.MustCompile(`^ {0,3}#{1,6}([ \t]|$)`)
	listItemRe   = regexp.MustCompile(`^ {0,3}([-*+]|[0-9]{1,9}[.)])([ \t]|$)`)
)

// isQuoteLine reports whether line is part of a block quote.
func isQuoteLine(line string) bool {
	return strings.HasPrefix(strings.TrimSpace(line), ">")
}

// startsBlock reports whether line begins a new Markdown block: a heading, a
// list item, a block quote or a table row. A code span cannot cross into it.
func startsBlock(line string) bool {
	trimmed := strings.TrimSpace(line)
	return atxHeadingRe.MatchString(line) || listItemRe.MatchString(line) || strings.HasPrefix(trimmed, ">") || strings.HasPrefix(trimmed, "|")
}

// maskCodeSpans blanks out each code span in text, keeping newlines. As in
// CommonMark, a span opens with a run of backticks and closes at the next
// run of exactly the same length; a run with no match is literal text, and a
// backslash-escaped backtick does not open a span. It runs in linear time:
// each run is linked once to the next run of the same length.
func maskCodeSpans(text string) string {
	if !strings.Contains(text, "`") {
		return text
	}
	b := []byte(text)
	type run struct{ start, n int }
	var runs []run
	for i := 0; i < len(b); {
		if b[i] != '`' {
			i++
			continue
		}
		j := i
		for j < len(b) && b[j] == '`' {
			j++
		}
		runs = append(runs, run{i, j - i})
		i = j
	}
	// next[k] is the index of the next run after k with the same length.
	next := make([]int, len(runs))
	lastByLen := make(map[int]int)
	for k := len(runs) - 1; k >= 0; k-- {
		if idx, ok := lastByLen[runs[k].n]; ok {
			next[k] = idx
		} else {
			next[k] = -1
		}
		lastByLen[runs[k].n] = k
	}
	for k := 0; k < len(runs); k++ {
		r := runs[k]
		if escaped(b, r.start) {
			continue
		}
		c := next[k]
		if c < 0 {
			continue
		}
		closing := runs[c]
		for i := r.start; i < closing.start+closing.n; i++ {
			if b[i] != '\n' {
				b[i] = ' '
			}
		}
		k = c // runs inside the span are code, not delimiters
	}
	return string(b)
}

func collectDefinedAcronyms(lines []string) map[string]bool {
	defined := make(map[string]bool)
	inGlossary := false
	for _, line := range lines {
		if isMarkdownHeading(line) {
			heading := normalizeHeading(line)
			inGlossary = strings.Contains(heading, "glossary") || strings.Contains(heading, "definitions")
		}
		for _, match := range parentheticalRe.FindAllStringSubmatch(line, -1) {
			defined[match[1]] = true
		}
		if inGlossary {
			for _, token := range acronymRe.FindAllString(line, -1) {
				defined[token] = true
			}
		}
	}
	return defined
}
