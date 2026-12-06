package app

import (
	"strings"
	"testing"

	"github.com/gurucoyote/remu/internal/protocol"
)

// Lowercasing İ yields two runes, so an index from the folded line must not be
// used on the original bytes: it lands wrong or panics when it is too large.
func TestFindScreenMatchKeepsTheColumnWithExpandingLowercase(t *testing.T) {
	screen := protocol.ScreenSnapshot{Text: "eins\nİstanbul ÖLÇÜ\n"}
	match, ok := findScreenMatch(screen, "ölçü", false)
	if !ok {
		t.Fatal("folded match not found")
	}
	if match.Line != 2 {
		t.Fatalf("line %d, want 2", match.Line)
	}
	if match.Column != 10 {
		t.Fatalf("column %d, want 10 (Ö is the tenth rune)", match.Column)
	}
	if match.Text != "İstanbul ÖLÇÜ" {
		t.Fatalf("text %q is not the screen line", match.Text)
	}

	// The same needle at the end of a line must not slice past the original.
	if got := indexFold("aİ", strings.ToLower("İ")); got != 1 {
		t.Fatalf("indexFold returned %d, want byte offset 1", got)
	}
	if got := indexFold("İİ", strings.ToLower("İ")); got != 0 {
		t.Fatalf("indexFold returned %d, want 0", got)
	}
}
