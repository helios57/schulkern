package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The guides of the MCP server (slice 1D.22; REQ-TECH-RPC-016, API-AND-MCP §7): the resources schulkern://guide/start,
// schulkern://guide/warnings, schulkern://guide/glossary and schulkern://personas are copies of docs/api/README.md, of
// its section on errors and warnings, of docs/GLOSSARY.md and of the personas of PROFILES §1, embedded like the rest
// of internal/apidocs (the generated code gate fails when a copy differs from its source).

// guide is one file the generator copies: its name in internal/apidocs and its text.
type guide struct {
	name, text string
}

// guideFiles reads the sources and returns the guides.
func guideFiles(readme, glossary, profiles string) ([]guide, error) {
	read := func(path string) (string, error) {
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		return strings.ReplaceAll(string(raw), "\r\n", "\n"), nil
	}
	start, err := read(readme)
	if err != nil {
		return nil, err
	}
	warnings, err := section(start, "## 3. Errors and Warnings")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", readme, err)
	}
	importing, err := section(start, "## 7. Importing People")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", readme, err)
	}
	gloss, err := read(glossary)
	if err != nil {
		return nil, err
	}
	people, err := read(profiles)
	if err != nil {
		return nil, err
	}
	personas, err := section(people, "## 1. Personas")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", profiles, err)
	}
	return []guide{
		{"guide-start.md", start},
		{"guide-warnings.md", warnings},
		{"guide-import.md", importing},
		{"guide-glossary.md", gloss},
		{"personas.md", "# Personas\n\nThe fictional people of the *Spiel-Schule*: use them in examples, never real people.\n\n" + personas},
	}, nil
}

// section is the text from the heading (a whole line) to the next heading of the same level, without the heading.
func section(text, heading string) (string, error) {
	lines := strings.Split(text, "\n")
	level := heading[:strings.IndexByte(heading, ' ')+1]
	for i, l := range lines {
		if strings.TrimSpace(l) != heading {
			continue
		}
		end := len(lines)
		for j := i + 1; j < len(lines); j++ {
			if strings.HasPrefix(lines[j], level) {
				end = j
				break
			}
		}
		return strings.TrimSpace(strings.Join(lines[i+1:end], "\n")) + "\n", nil
	}
	return "", fmt.Errorf("no heading %q", heading)
}

// writeGuides writes the guides into out.
func writeGuides(out string, guides []guide) error {
	for _, g := range guides {
		if err := os.WriteFile(filepath.Join(out, g.name), []byte(g.text), 0o644); err != nil {
			return err
		}
	}
	return nil
}
