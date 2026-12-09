package spec

import (
	"slices"
	"testing"
)

func TestFencedLines(t *testing.T) {
	cases := map[string]struct {
		lines []string
		want  []bool
	}{
		"simple block": {
			lines: []string{"text", "```go", "code", "```", "after"},
			want:  []bool{false, true, true, true, false},
		},
		"a shorter fence does not close a longer one": {
			lines: []string{"````", "```", "## Plan", "````", "after"},
			want:  []bool{true, true, true, true, false},
		},
		"the other fence character does not close it": {
			lines: []string{"~~~", "```", "~~~", "after"},
			want:  []bool{true, true, true, false},
		},
		"a closing fence may not carry text": {
			lines: []string{"```", "``` not a close", "```", "after"},
			want:  []bool{true, true, true, false},
		},
		"unclosed runs to the end": {
			lines: []string{"text", "~~~", "code"},
			want:  []bool{false, true, true},
		},
		"a fence inside a list item": {
			lines: []string{"- ```go", "  example", "  ```", "", "## Plan"},
			want:  []bool{true, true, true, false, false},
		},
		"a fence inside a block quote": {
			lines: []string{"> ```", "> code", "> ```", "after"},
			want:  []bool{true, true, true, false},
		},
		"two backticks are not a fence": {
			lines: []string{"``", "text"},
			want:  []bool{false, false},
		},
		"indented four spaces is not a fence": {
			lines: []string{"    ```", "text"},
			want:  []bool{false, false},
		},
		"a backtick info string with a backtick is not a fence": {
			lines: []string{"``` a`b", "text"},
			want:  []bool{false, false},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := FencedLines(tc.lines); !slices.Equal(got, tc.want) {
				t.Errorf("FencedLines = %v, want %v", got, tc.want)
			}
		})
	}
}
