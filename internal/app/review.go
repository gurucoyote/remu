package app

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/protocol"
	"github.com/gurucoyote/remu/internal/session"
)

func newScreenLineCmd() *cobra.Command {
	var lineNumber int

	cmd := &cobra.Command{
		Use:   "screen-line [session]",
		Short: "Show a single line from the current rendered screen",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionName, err := resolveSessionArg(args)
			if err != nil {
				return err
			}
			paths, err := session.ResolvePaths(sessionName)
			if err != nil {
				return err
			}

			snapshot, err := loadScreenSnapshot(paths, sessionName)
			if err != nil {
				return err
			}
			line, lineIdx, err := snapshotLine(snapshot, lineNumber)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%d:%s", lineIdx, line)
			return err
		},
	}
	cmd.Flags().IntVar(&lineNumber, "line", 0, "1-based line number; defaults to the cursor line")
	return cmd
}

func newScreenWordCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "screen-word [session]",
		Short: "Show the word around the cursor on the rendered screen",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionName, err := resolveSessionArg(args)
			if err != nil {
				return err
			}
			paths, err := session.ResolvePaths(sessionName)
			if err != nil {
				return err
			}

			snapshot, err := loadScreenSnapshot(paths, sessionName)
			if err != nil {
				return err
			}
			word, err := snapshotWord(snapshot)
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), word)
			return err
		},
	}
}

func newScreenSearchCmd() *cobra.Command {
	var caseSensitive bool

	cmd := &cobra.Command{
		Use:   "screen-search <query> [session]",
		Short: "Search the current rendered screen for text",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) < 1 || len(args) > 2 {
				return fmt.Errorf("requires a query and optional session name")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			query := args[0]
			sessionArgs := []string{}
			if len(args) == 2 {
				sessionArgs = []string{args[1]}
			}

			sessionName, err := resolveSessionArg(sessionArgs)
			if err != nil {
				return err
			}
			paths, err := session.ResolvePaths(sessionName)
			if err != nil {
				return err
			}

			snapshot, err := loadScreenSnapshot(paths, sessionName)
			if err != nil {
				return err
			}
			match, err := searchSnapshot(snapshot, query, caseSensitive)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%d:%d:%s", match.Line, match.Column, match.Text)
			return err
		},
	}
	cmd.Flags().BoolVar(&caseSensitive, "case-sensitive", false, "match case exactly")
	return cmd
}

func snapshotLine(snapshot protocol.ScreenSnapshot, explicitLine int) (string, int, error) {
	lines := snapshotLines(snapshot)
	if len(lines) == 0 {
		return "", 0, fmt.Errorf("screen is empty")
	}

	line := explicitLine
	if line <= 0 {
		line = snapshot.CursorRow
	}
	if line <= 0 {
		line = 1
	}
	if line > len(lines) {
		return "", 0, fmt.Errorf("line %d is outside the visible screen", line)
	}
	return lines[line-1], line, nil
}

func snapshotWord(snapshot protocol.ScreenSnapshot) (string, error) {
	line, _, err := snapshotLine(snapshot, 0)
	if err != nil {
		return "", err
	}
	runes := []rune(line)
	if len(runes) == 0 {
		return "", fmt.Errorf("cursor line is empty")
	}

	cursor := max(snapshot.CursorCol-1, 0)
	if cursor >= len(runes) {
		cursor = len(runes) - 1
	}

	idx := cursor
	if !isWordRune(runes[idx]) {
		left := idx - 1
		for left >= 0 && !isWordRune(runes[left]) {
			left--
		}
		if left >= 0 {
			idx = left
		} else {
			right := cursor + 1
			for right < len(runes) && !isWordRune(runes[right]) {
				right++
			}
			if right >= len(runes) {
				return "", fmt.Errorf("no word found on cursor line")
			}
			idx = right
		}
	}

	start := idx
	for start > 0 && isWordRune(runes[start-1]) {
		start--
	}
	end := idx
	for end < len(runes)-1 && isWordRune(runes[end+1]) {
		end++
	}
	return string(runes[start : end+1]), nil
}

type screenMatch struct {
	Line   int
	Column int
	Text   string
}

func searchSnapshot(snapshot protocol.ScreenSnapshot, query string, caseSensitive bool) (screenMatch, error) {
	match, ok := findScreenMatch(snapshot, query, caseSensitive)
	if !ok {
		return screenMatch{}, fmt.Errorf("query not found on visible screen")
	}
	return match, nil
}

func findScreenMatch(snapshot protocol.ScreenSnapshot, query string, caseSensitive bool) (screenMatch, bool) {
	lines := snapshotLines(snapshot)
	if query == "" {
		return screenMatch{}, false
	}

	needle := query
	if !caseSensitive {
		needle = strings.ToLower(query)
	}
	for i, line := range lines {
		byteIdx := -1
		if caseSensitive {
			byteIdx = strings.Index(line, needle)
		} else {
			// Lowercasing can change byte lengths (İ becomes two runes), so an
			// index found in the folded text must be mapped back to the original
			// before slicing it.
			byteIdx = indexFold(line, needle)
		}
		if byteIdx < 0 {
			continue
		}
		return screenMatch{
			Line:   i + 1,
			Column: utf8.RuneCountInString(line[:byteIdx]) + 1,
			Text:   line,
		}, true
	}
	return screenMatch{}, false
}

// indexFold finds needle in line ignoring case and returns the byte offset in
// line, not in the folded copy.
func indexFold(line, needle string) int {
	foldedLine, offsets := foldWithOffsets(line)
	foldedNeedle := strings.ToLower(needle)
	index := strings.Index(foldedLine, foldedNeedle)
	if index < 0 || index >= len(offsets) {
		return -1
	}
	return offsets[index]
}

// foldWithOffsets lowercases rune by rune and remembers, for every byte of the
// folded text, which byte of the original it came from. A rune whose lowercase
// form is longer (or shorter) therefore still slices the original correctly.
func foldWithOffsets(line string) (string, []int) {
	var folded strings.Builder
	var offsets []int
	bytePos := 0
	for _, r := range line {
		lower := strings.ToLower(string(r))
		for range lower {
			offsets = append(offsets, bytePos)
		}
		folded.WriteString(lower)
		bytePos += len(string(r))
	}
	return folded.String(), offsets
}

func snapshotLines(snapshot protocol.ScreenSnapshot) []string {
	if snapshot.Text == "" {
		return nil
	}
	return strings.Split(snapshot.Text, "\n")
}

func isWordRune(r rune) bool {
	return !unicode.IsSpace(r)
}
