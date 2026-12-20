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
	clean := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.In(r, unicode.Cf) && r != '\u200c' && r != '\u200d':
			return -1
		}
		return r
	}, ansi.Strip(raw))
	return strings.Join(strings.Fields(clean), " ")
}

func mailCursorMark(theme Theme) string {
	if theme.PlainMailSymbols {
		return ">"
	}
	return "›"
}

// timelineCompatibleText substitutes only pictographs with uncertain cell
// widths. Never alter the stored row, message or selectable reader text.
func timelineCompatibleText(value, replacement string) string {
	if !strings.ContainsFunc(value, func(r rune) bool {
		return r >= 0x1f000 && r <= 0x1faff || r >= 0x2300 && r <= 0x27ff || r == 0xfe0f
	}) {
		return value
	}
	var out strings.Builder
	for len(value) > 0 {
		cluster, width := ansi.FirstGraphemeCluster(value, ansi.GraphemeWidth)
		r, _ := utf8.DecodeRuneInString(cluster)
		if width == 2 && (r >= 0x1f000 && r <= 0x1faff || r >= 0x2300 && r <= 0x27ff || strings.ContainsRune(cluster, 0xfe0f)) {
			out.WriteString(replacement)
		} else {
			out.WriteString(cluster)
		}
		value = value[len(cluster):]
	}
	return out.String()
}
