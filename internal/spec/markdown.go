package spec

import (
	"regexp"
	"strings"
)

// FencedLines reports, for each line, whether it belongs to a fenced code
// block, fence lines included. It follows CommonMark: a fence is a run of at
// least three backticks or tildes indented by at most three spaces; a
// backtick fence's info string may not contain a backtick; the block closes
// at a fence of the same character that is at least as long and has nothing
// after it but spaces; an unclosed block runs to the end of the document.
func FencedLines(lines []string) []bool {
	fenced := make([]bool, len(lines))
	var openChar byte
	openLen := 0
	for i, line := range lines {
		char, n, rest, ok := fenceRun(line)
		if openLen == 0 {
			if ok && (char != '`' || !strings.Contains(rest, "`")) {
				openChar, openLen = char, n
				fenced[i] = true
			}
			continue
		}
		fenced[i] = true
		if ok && char == openChar && n >= openLen && strings.TrimSpace(rest) == "" {
			openLen = 0
		}
	}
	return fenced
}

// containerPrefixRe matches the list markers and block-quote markers that
// may come before a fence, as in "- ```go" or "> ```".
var containerPrefixRe = regexp.MustCompile(`^ {0,3}(?:(?:[-*+]|[0-9]{1,9}[.)])[ \t]+|>[ \t]?)+`)

// fenceRun reads a possible fence at the start of line, after any list or
// block-quote markers: its character, the length of the run and the text
// after it.
func fenceRun(line string) (char byte, n int, rest string, ok bool) {
	if loc := containerPrefixRe.FindStringIndex(line); loc != nil {
		line = line[loc[1]:]
	}
	indent := 0
	for indent < len(line) && line[indent] == ' ' {
		indent++
	}
	if indent > 3 || indent >= len(line) {
		return 0, 0, "", false
	}
	char = line[indent]
	if char != '`' && char != '~' {
		return 0, 0, "", false
	}
	end := indent
	for end < len(line) && line[end] == char {
		end++
	}
	n = end - indent
	if n < 3 {
		return 0, 0, "", false
	}
	return char, n, line[end:], true
}
