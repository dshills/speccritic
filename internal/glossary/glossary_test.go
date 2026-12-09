package glossary

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	g := Parse("glossary.md", strings.Join([]string{
		"# Project glossary",
		"",
		"Terms used across every spec.",
		"",
		"- **AHR**: Animal Health Record, this product.",
		"- **Wean date** (also: weaning date, weaned on) — the day a piglet leaves the sow.",
		"* **WBC** - white blood cell count",
		"1. **RFID**: radio-frequency identification tag on each animal.",
		"- not a term line",
		"- **EID** (aka: electronic ID):",
		"- **PDF**, **XLSX** and **CSV**: export formats.",
	}, "\n"))
	want := []Term{
		{Name: "AHR", Definition: "Animal Health Record, this product."},
		{Name: "Wean date", Aliases: []string{"weaning date", "weaned on"}, Definition: "the day a piglet leaves the sow."},
		{Name: "WBC", Definition: "white blood cell count"},
		{Name: "RFID", Definition: "radio-frequency identification tag on each animal."},
		{Name: "EID", Aliases: []string{"electronic ID"}},
		{Name: "PDF", Definition: "export formats."},
		{Name: "XLSX", Definition: "export formats."},
		{Name: "CSV", Definition: "export formats."},
	}
	if len(g.Terms) != len(want) {
		t.Fatalf("terms = %+v, want %d", g.Terms, len(want))
	}
	for i, w := range want {
		got := g.Terms[i]
		if got.Name != w.Name || got.Definition != w.Definition || !slices.Equal(got.Aliases, w.Aliases) {
			t.Errorf("term %d = %+v, want %+v", i, got, w)
		}
	}
	names := g.Names()
	for _, n := range []string{"AHR", "weaning date", "EID", "electronic ID"} {
		if !slices.Contains(names, n) {
			t.Errorf("Names() = %v, missing %q", names, n)
		}
	}
	if !strings.Contains(g.Text, "Terms used across every spec.") {
		t.Error("the glossary text shown to the model lost its prose")
	}
}

// A glossary reaches the model, so secrets in it are redacted like a spec.
func TestParseRedactsSecrets(t *testing.T) {
	g := Parse("glossary.md", "- **Test key**: the staging key is AKIAABCDEFGHIJKLMNOP\n")
	if strings.Contains(g.Text, "AKIAABCDEFGHIJKLMNOP") {
		t.Fatalf("secret reached the glossary text: %q", g.Text)
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope.md")); err == nil {
		t.Fatal("Load of a missing file succeeded")
	}
}

func TestDiscover(t *testing.T) {
	root := t.TempDir()
	mustMkdir := func(p string) {
		t.Helper()
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	repo := filepath.Join(root, "repo")
	specDir := filepath.Join(repo, "specs", "AHR-1-thing")
	mustMkdir(specDir)
	mustMkdir(filepath.Join(repo, ".git"))

	// None anywhere.
	if got, err := Discover(specDir); err != nil || got != "" {
		t.Fatalf("Discover = %q, %v, want none", got, err)
	}

	// One above the repository root is never used.
	mustMkdir(filepath.Join(root, ".speccritic"))
	if err := os.WriteFile(filepath.Join(root, DefaultPath), []byte("- **X**: y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := Discover(specDir); got != "" {
		t.Fatalf("Discover = %q, want the search to stop at the repository root", got)
	}

	// The repository's own glossary is found from a spec folder below it.
	mustMkdir(filepath.Join(repo, ".speccritic"))
	repoGlossary := filepath.Join(repo, DefaultPath)
	if err := os.WriteFile(repoGlossary, []byte("- **AHR**: product\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := Discover(specDir); err != nil || got != repoGlossary {
		t.Fatalf("Discover = %q, %v, want %q", got, err, repoGlossary)
	}

	// A closer one wins.
	mustMkdir(filepath.Join(repo, "specs", ".speccritic"))
	closer := filepath.Join(repo, "specs", DefaultPath)
	if err := os.WriteFile(closer, []byte("- **X**: y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := Discover(specDir); got != closer {
		t.Fatalf("Discover = %q, want the nearer %q", got, closer)
	}
}
