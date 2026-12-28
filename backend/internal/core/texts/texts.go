// Package texts is what the texts share that the school writes itself: the words in braces that a value stands for, and the simple formatting of
// paragraphs, bold words and lists (REQ-CUST-ACAD-102, REQ-CUST-COMM-031). What comes out are plain runs of text, never markup.
package texts

import (
	"regexp"
	"slices"
	"strings"

	"github.com/helios57/schulkern/backend/internal/core/command"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

var (
	braces = regexp.MustCompile(`\{([^{}\n]*)\}`)
	bold   = regexp.MustCompile(`\*\*([^*\s](?:[^*\n]*[^*\s])?)\*\*`)
)

// Used are the placeholders of the texts, each once; INVALID_ARGUMENT "placeholder:<word>" for one that is not among the words.
func Used(words []string, texts ...string) ([]string, error) {
	var out []string
	for _, text := range texts {
		for _, m := range braces.FindAllStringSubmatch(text, -1) {
			if !slices.Contains(words, m[1]) {
				return nil, command.Invalid("placeholder:" + m[1])
			}
			if !slices.Contains(out, m[1]) {
				out = append(out, m[1])
			}
		}
	}
	return out, nil
}

// Fill puts the values in the place of the words; a word without one stays in its braces.
func Fill(text string, values map[string]string) string {
	return braces.ReplaceAllStringFunc(text, func(s string) string {
		if v := values[s[1:len(s)-1]]; v != "" {
			return v
		}
		return s
	})
}

// Format reads a text line by line: every line is a paragraph, one that begins with "- " a point of a list, and **words** are bold. The values are
// put in after the text was read, so a value never formats anything. nil for a text without a word.
func Format(title, body string, values map[string]string) *commonv1.FormattedText {
	out := &commonv1.FormattedText{Title: Fill(strings.TrimSpace(title), values)}
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		block := &commonv1.TextBlock{}
		if rest, ok := strings.CutPrefix(line, "- "); ok {
			block.Bullet, line = true, strings.TrimSpace(rest)
		}
		add := func(text string, strong bool) {
			if text != "" {
				block.Runs = append(block.Runs, &commonv1.TextRun{Text: Fill(text, values), Bold: strong})
			}
		}
		at := 0
		for _, m := range bold.FindAllStringSubmatchIndex(line, -1) {
			add(line[at:m[0]], false)
			add(line[m[2]:m[3]], true)
			at = m[1]
		}
		if add(line[at:], false); len(block.Runs) > 0 {
			out.Blocks = append(out.Blocks, block)
		}
	}
	if len(out.Blocks) == 0 {
		return nil
	}
	return out
}

// Box is a formatted text as it is drawn on paper; nil for none.
func Box(t *commonv1.FormattedText) *pdf.TextBox {
	if t == nil {
		return nil
	}
	out := &pdf.TextBox{Title: t.GetTitle()}
	for _, b := range t.GetBlocks() {
		x := pdf.TextBlock{Bullet: b.GetBullet()}
		for _, r := range b.GetRuns() {
			x.Runs = append(x.Runs, pdf.TextRun{Text: r.GetText(), Bold: r.GetBold()})
		}
		out.Blocks = append(out.Blocks, x)
	}
	return out
}
