// Package glossary loads a project glossary: terms defined once for every
// specification in a project, so that a review does not report them as
// undefined acronyms or inconsistent terminology on every spec.
//
// A glossary is a Markdown file. Each term is a list item that starts with
// the term in bold, optionally followed by its aliases, then its definition:
//
//   - **AHR**: Animal Health Record, this product.
//   - **Wean date** (also: weaning date, weaned on): the day a piglet leaves the sow.
//
// One entry may name several terms that share a definition:
//
//   - **PDF**, **XLSX**: exported document and spreadsheet formats.
//
// Other lines are kept as text for the reviewing model but define no term.
package glossary

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/dshills/speccritic/internal/redact"
)

// DefaultPath is where a project keeps its glossary, relative to a directory
// that holds specs or to the repository root.
const DefaultPath = ".speccritic/glossary.md"

// Term is one defined term.
type Term struct {
	Name       string
	Aliases    []string
	Definition string
}

// Glossary is a loaded project glossary.
type Glossary struct {
	// Path is where the glossary was read from.
	Path string
	// Text is the whole file after secret redaction, as the reviewing model
	// is shown it.
	Text  string
	Terms []Term
	// Hash identifies the glossary's content, so a review made with another
	// glossary can be told apart.
	Hash string
}

// termLine matches a list item that starts with one or more bold terms:
// "- **Term**", "* **A**, **B**" or "1. **Term**", with an optional
// "(also: a, b)" after them, then the rest of the line.
var termLine = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+(\*\*[^*]+\*\*(?:\s*(?:,|/|\band\b|\bor\b)\s*\*\*[^*]+\*\*)*)\s*(?:\(\s*(?i:also|aka|alias(?:es)?)\s*:?\s*([^)]*)\))?\s*(.*)$`)

// boldRe finds each bold term in a termLine's leading terms.
var boldRe = regexp.MustCompile(`\*\*([^*]+)\*\*`)

// Load reads and parses the glossary at path. Secrets in it are redacted
// before it can reach a model.
func Load(path string) (*Glossary, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading glossary: %w", err)
	}
	return Parse(path, string(data)), nil
}

// Parse reads a glossary from text. name is used as its Path.
func Parse(name, text string) *Glossary {
	g := &Glossary{Path: name, Text: redact.Redact(text)}
	sum := sha256.Sum256([]byte(g.Text))
	g.Hash = "sha256:" + hex.EncodeToString(sum[:])
	for _, line := range strings.Split(g.Text, "\n") {
		m := termLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		definition := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(m[3]), ":—–-"))
		var aliases []string
		for _, alias := range strings.Split(m[2], ",") {
			if alias = strings.TrimSpace(alias); alias != "" {
				aliases = append(aliases, alias)
			}
		}
		for _, bold := range boldRe.FindAllStringSubmatch(m[1], -1) {
			if name := strings.TrimSpace(bold[1]); name != "" {
				g.Terms = append(g.Terms, Term{Name: name, Aliases: aliases, Definition: definition})
			}
		}
	}
	return g
}

// Names returns every term name and alias.
func (g *Glossary) Names() []string {
	if g == nil {
		return nil
	}
	var names []string
	for _, t := range g.Terms {
		names = append(names, t.Name)
		names = append(names, t.Aliases...)
	}
	return names
}

// Discover looks for DefaultPath in startDir and each directory above it,
// stopping after the first directory that holds a .git entry (the repository
// root) or at the filesystem root. It returns the glossary's path, or "" when
// there is none.
func Discover(startDir string) (string, error) {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return "", err
	}
	for {
		candidate := filepath.Join(dir, DefaultPath)
		info, err := os.Stat(candidate)
		switch {
		case err == nil && !info.IsDir():
			return candidate, nil
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return "", fmt.Errorf("checking %s: %w", candidate, err)
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return "", nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}
