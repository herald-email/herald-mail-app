package app

import "strings"

func (m *Model) configuredSignature() string {
	if m == nil {
		return ""
	}
	account := m.composeSelectedAccount()
	// The backend account snapshot can predate a Settings save.
	if m.cfg != nil && len(m.cfg.Sources) > 0 {
		id := account.SourceID
		if id == "" {
			id = m.activeSourceID
		}
		var single string
		count := 0
		for _, source := range m.cfg.NormalizedSources() {
			if source.Kind != "mail" {
				continue
			}
			if source.ID == string(id) {
				return normalizeSignatureText(source.Compose.Signature.Text)
			}
			single = source.Compose.Signature.Text
			count++
		}
		if id == "" && count == 1 {
			return normalizeSignatureText(single)
		}
	}
	if strings.TrimSpace(account.Signature) != "" {
		return normalizeSignatureText(account.Signature)
	}
	if m.cfg == nil {
		return ""
	}
	return normalizeSignatureText(m.cfg.Compose.Signature.Text)
}

func normalizeSignatureText(raw string) string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	lines := strings.Split(raw, "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	for i, line := range lines {
		if line == "--" {
			lines[i] = "-- "
		}
	}
	return strings.Join(lines, "\n")
}

func appendSignature(body, signature string) string {
	signature = normalizeSignatureText(signature)
	if signature == "" {
		return body
	}
	if strings.TrimSpace(body) == "" {
		return "\n\n" + signature
	}
	if strings.HasSuffix(strings.TrimRight(body, " \t\r\n"), signature) {
		return body
	}
	return strings.TrimRight(body, "\r\n") + "\n\n\n" + signature
}

func (m *Model) applyConfiguredSignatureToComposeBody() {
	signature := m.configuredSignature()
	if signature == "" {
		return
	}
	body := m.composeBody.Value()
	next := appendSignature(body, signature)
	if next == body {
		return
	}
	m.composeBody.SetValue(next)
	m.composeBody.MoveToBegin()
}

func (m *Model) composeBodyHasUserContent() bool {
	body := m.composeBody.Value()
	if strings.TrimSpace(body) == "" {
		return false
	}
	signature := m.configuredSignature()
	if signature != "" && strings.TrimSpace(body) == strings.TrimSpace(signature) {
		return false
	}
	return true
}
