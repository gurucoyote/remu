package app

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/gurucoyote/remu/internal/protocol"
)

// formatStyledScreen renders one plain-text line per screen row. Styled runs
// are wrapped in [attrs]...[/] so a screen reader reads the text and its
// attributes in one pass, and the output stays greppable.
func formatStyledScreen(screen protocol.StyledScreen) string {
	var b strings.Builder

	fmt.Fprintf(&b, "%dx%d, cursor row %d column %d", screen.Cols, screen.Rows, screen.CursorRow, screen.CursorCol)
	if screen.Alternate {
		b.WriteString(", alternate screen")
	}
	b.WriteString("\n")

	byRow := make(map[int][]protocol.StyledSpan, len(screen.Spans))
	for _, span := range screen.Spans {
		byRow[span.Row] = append(byRow[span.Row], span)
	}

	for row := 1; row <= screen.Rows; row++ {
		spans := byRow[row]
		if len(spans) == 0 && row != screen.CursorRow {
			continue
		}
		fmt.Fprintf(&b, "%02d: ", row)
		if len(spans) == 0 {
			b.WriteString("(empty)")
			b.WriteString("\n")
			continue
		}
		col := 1
		for _, span := range spans {
			if span.Col > col {
				b.WriteString(strings.Repeat(" ", span.Col-col))
			}
			attrs := describeAttrs(span)
			if attrs == "" {
				b.WriteString(span.Text)
			} else {
				fmt.Fprintf(&b, "[%s]%s[/]", attrs, span.Text)
			}
			col = span.Col + utf8.RuneCountInString(span.Text)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func describeAttrs(span protocol.StyledSpan) string {
	var parts []string
	if span.Bold {
		parts = append(parts, "bold")
	}
	if span.Dim {
		parts = append(parts, "dim")
	}
	if span.Italic {
		parts = append(parts, "italic")
	}
	if span.Reverse {
		parts = append(parts, "reverse")
	}
	if span.Strikethrough {
		parts = append(parts, "strikethrough")
	}
	if span.Underline != "" {
		parts = append(parts, "underline="+span.Underline)
	}
	if span.Fg != "" {
		parts = append(parts, "fg="+span.Fg)
	}
	if span.Bg != "" {
		parts = append(parts, "bg="+span.Bg)
	}
	if span.Link != "" {
		parts = append(parts, "link="+span.Link)
	}
	return strings.Join(parts, ", ")
}
