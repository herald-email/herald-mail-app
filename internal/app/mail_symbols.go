package app

import (
	"strings"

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
