package context

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/dshills/speccritic/internal/redact"
)

// ContextFile holds a loaded grounding document after redaction.
type ContextFile struct {
	Path    string
	Content string // after redaction
	// Glossary marks the project glossary, which is shown to the model in
	// its own block and read under the system prompt's glossary rule.
	Glossary bool
}

// Load reads a list of context files from disk and redacts each one.
func Load(paths []string) ([]ContextFile, error) {
	files := make([]ContextFile, 0, len(paths))
	for _, p := range paths {
		content, err := redact.RedactFile(p)
		if err != nil {
			return nil, fmt.Errorf("loading context file %q: %w", p, err)
		}
		files = append(files, ContextFile{
			Path:    p,
			Content: content,
		})
	}
	return files, nil
}

// FormatForPrompt wraps each context file in XML-style tags for prompt
// insertion. The project glossary comes first, in a <project_glossary> block.
func FormatForPrompt(files []ContextFile) string {
	if len(files) == 0 {
		return ""
	}
	var sb strings.Builder
	write := func(tag string, f ContextFile) {
		fmt.Fprintf(&sb, "<%s file=%q>\n", tag, filepath.Base(f.Path))
		sb.WriteString(f.Content)
		if !strings.HasSuffix(f.Content, "\n") {
			sb.WriteString("\n")
		}
		fmt.Fprintf(&sb, "</%s>\n", tag)
	}
	for _, f := range files {
		if f.Glossary {
			write("project_glossary", f)
		}
	}
	for _, f := range files {
		if !f.Glossary {
			write("context", f)
		}
	}
	return sb.String()
}
