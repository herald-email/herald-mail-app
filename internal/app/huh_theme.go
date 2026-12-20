package app

import (
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
)

func heraldHuhTheme(isDark bool) *huh.Styles {
	styles := huh.ThemeCharm(isDark)
	unsetForeground := func(style lipgloss.Style) lipgloss.Style {
		return style.UnsetForeground().Faint(false)
	}
	dimHelp := func(style lipgloss.Style) lipgloss.Style {
		return defaultTheme.Chrome.FormHelp.Apply(style)
	}

	styles.Help.Ellipsis = dimHelp(styles.Help.Ellipsis)
	styles.Help.ShortKey = dimHelp(styles.Help.ShortKey)
	styles.Help.ShortDesc = dimHelp(styles.Help.ShortDesc)
	styles.Help.ShortSeparator = dimHelp(styles.Help.ShortSeparator)
	styles.Help.FullKey = dimHelp(styles.Help.FullKey)
	styles.Help.FullDesc = dimHelp(styles.Help.FullDesc)
	styles.Help.FullSeparator = dimHelp(styles.Help.FullSeparator)

	styles.Focused.Description = unsetForeground(styles.Focused.Description)
	styles.Blurred.Description = unsetForeground(styles.Blurred.Description)
	styles.Group.Description = unsetForeground(styles.Group.Description)
	styles.Focused.UnselectedPrefix = unsetForeground(styles.Focused.UnselectedPrefix)
	styles.Blurred.UnselectedPrefix = unsetForeground(styles.Blurred.UnselectedPrefix)
	styles.Focused.TextInput.Placeholder = unsetForeground(styles.Focused.TextInput.Placeholder)
	styles.Blurred.TextInput.Placeholder = unsetForeground(styles.Blurred.TextInput.Placeholder)

	return styles
}

// The settings form and the surrounding application share the same palette.
// Preserve Huh's cursor strings, focus border and button padding.
func (s *Settings) settingsFormTheme(isDark bool) *huh.Styles {
	styles := heraldHuhTheme(isDark)
	if s.panelTheme == nil {
		return styles
	}
	t := s.panelTheme
	styles.Group.Title = t.Chrome.TitleBar.Apply(styles.Group.Title)
	for _, field := range []*huh.FieldStyles{&styles.Focused, &styles.Blurred} {
		field.Title = t.Chrome.TitleBar.Apply(field.Title)
		field.NoteTitle = t.Chrome.TitleBar.Apply(field.NoteTitle)
		field.UnselectedOption = t.Text.Primary.Apply(field.UnselectedOption)
		field.SelectSelector = t.Chrome.TitleBar.Apply(field.SelectSelector)
		field.SelectedOption = t.Chrome.HintBar.Apply(field.SelectedOption).Bold(true)
		field.FocusedButton = t.Focus.SelectionActive.Apply(field.FocusedButton)
		field.BlurredButton = t.Chrome.HintBar.Apply(field.BlurredButton)
	}
	styles.Focused.SelectedOption = t.Focus.SelectionActive.Apply(styles.Focused.SelectedOption)
	styles.Focused.Base = styles.Focused.Base.BorderForeground(t.PanelBorderColor(true))
	return styles
}
