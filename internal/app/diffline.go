package app

import "strings"

// LineChange is one changed line between two screens: old and new text, and
// the line number in both. A removed line has no new text, an added one no old
// text.
type LineChange struct {
	Line int    `json:"line"`
	Old  string `json:"old,omitempty"`
	New  string `json:"new,omitempty"`
}

// diffLines compares two screens line by line. It uses a longest common
// subsequence, so an inserted line does not turn every following line into a
// change.
func diffLines(oldText, newText string) []LineChange {
	oldLines := splitScreenLines(oldText)
	newLines := splitScreenLines(newText)

	lcs := longestCommonSubsequence(oldLines, newLines)

	var changes []LineChange
	i, j := 0, 0
	for _, common := range lcs {
		// Lines before the next common line changed: they were replaced,
		// removed or added depending on how many sit on each side.
		for i < len(oldLines) && oldLines[i] != common {
			if j < len(newLines) && newLines[j] != common {
				changes = append(changes, LineChange{Line: i + 1, Old: oldLines[i], New: newLines[j]})
				i++
				j++
				continue
			}
			changes = append(changes, LineChange{Line: i + 1, Old: oldLines[i]})
			i++
		}
		for j < len(newLines) && newLines[j] != common {
			changes = append(changes, LineChange{Line: j + 1, New: newLines[j]})
			j++
		}
		i++
		j++
	}
	for ; i < len(oldLines); i++ {
		changes = append(changes, LineChange{Line: i + 1, Old: oldLines[i]})
	}
	for ; j < len(newLines); j++ {
		changes = append(changes, LineChange{Line: j + 1, New: newLines[j]})
	}
	return changes
}

func splitScreenLines(text string) []string {
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

func longestCommonSubsequence(a, b []string) []string {
	rows, cols := len(a)+1, len(b)+1
	table := make([][]int, rows)
	for i := range table {
		table[i] = make([]int, cols)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				table[i][j] = table[i+1][j+1] + 1
				continue
			}
			if table[i+1][j] >= table[i][j+1] {
				table[i][j] = table[i+1][j]
			} else {
				table[i][j] = table[i][j+1]
			}
		}
	}

	var out []string
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] == b[j]:
			out = append(out, a[i])
			i++
			j++
		case table[i+1][j] >= table[i][j+1]:
			i++
		default:
			j++
		}
	}
	return out
}
