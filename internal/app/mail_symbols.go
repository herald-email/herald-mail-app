package app

import (
	"strings"
	"unicode"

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
