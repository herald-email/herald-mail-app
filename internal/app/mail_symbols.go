package app

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

func mailSymbolPrefix(theme Theme, prefix string) string {
	if !theme.PlainMailSymbols {
		return prefix
	}
	return strings.NewReplacer("▸", ">", "▾", "v", "↩", "<", "↳", ">").Replace(prefix)
}

func mailStarStatus(theme Theme, starred bool) string {
	if theme.PlainMailSymbols {
		if starred {
			return "Starred"
		}
		return "Unstarred"
	}
	if starred {
		return "★ Starred"
	}
	return "☆ Unstarred"
}

// Bound by terminal cells without splitting a grapheme or ANSI sequence.
func timelineFitText(text string, width int) string {
	if width <= 0 {
		return ""
	}
	tail := "..."
	if width <= 3 {
		tail = ""
	}
	return ansi.Truncate(text, width, tail)
}

// mailHeaderText keeps user-authored graphemes, including emoji joins and
// accents, but never lets a header introduce terminal styling or new rows.
func mailHeaderText(raw string) string {
	return strings.Join(strings.Fields(mailSingleLine(raw)), " ")
}

// Filenames can contain repeated spaces that are significant on disk.
func mailSingleLine(raw string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.In(r, unicode.Cf) && r != '\u200c' && r != '\u200d':
			return -1
		}
		return r
	}, ansi.Strip(raw))
}

func mailCursorMark(theme Theme) string {
	if theme.PlainMailSymbols {
		return ">"
	}
	return "›"
}

// Apply the two-cell marker only to the final bordered pane, after wrapping
// and selection. Clipboard rows, editor values and full-screen mail stay literal.
func (m *Model) splitReaderText(content string) string {
	if m.timelineWideEmoji() {
		return content
	}
	return timelineCompatibleText(content, "[]")
}

// timelineCompatibleText substitutes only pictographs with uncertain cell
// widths. Never alter the stored row, message or selectable reader text.
func timelineCompatibleText(value, replacement string) string {
	return replaceUncertainEmoji(value, func(string) string { return replacement })
}

func replaceUncertainEmoji(value string, replacement func(string) string) string {
	if !strings.ContainsFunc(value, func(r rune) bool {
		return r >= 0x1f000 && r <= 0x1faff || r >= 0x2300 && r <= 0x27ff || r == 0xfe0f
	}) {
		return value
	}
	var out strings.Builder
	for len(value) > 0 {
		// Control sequences can contain Unicode, especially OSC 8 link targets.
		if value[0] == '\x1b' {
			seq, _, n, _ := ansi.DecodeSequence(value, 0, nil)
			if n > 0 {
				out.WriteString(seq)
				value = value[n:]
				continue
			}
		}
		cluster, width := ansi.FirstGraphemeCluster(value, ansi.GraphemeWidth)
		r, _ := utf8.DecodeRuneInString(cluster)
		if width == 2 && (r >= 0x1f000 && r <= 0x1faff || r >= 0x2300 && r <= 0x27ff || strings.ContainsRune(cluster, 0xfe0f)) {
			out.WriteString(replacement(cluster))
		} else {
			out.WriteString(cluster)
		}
		value = value[len(cluster):]
	}
	return out.String()
}
