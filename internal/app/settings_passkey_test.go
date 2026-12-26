package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/config"
)

func TestSettingsMCPPasskeyEnrollmentAndCancel(t *testing.T) {
	cfg := &config.Config{}
	before := cfg.Sharing
	s := inlineRow(t, cfg, settingsPanelSectionMCP, "Enroll passkey")
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if s.menu.passkey == nil || s.form != nil {
		t.Fatal("expected independent passkey enrollment screen")
	}
	for _, size := range [][2]int{{220, 50}, {80, 24}} {
		view := renderSettingsViewForTest(t, s, size[0], size[1])
		if !strings.Contains(view, "Enroll passkey") || !strings.Contains(view, "OAuth issuer") {
			t.Fatalf("enrollment prompt missing for %vx%v", size[0], size[1])
		}
	}
	s.menu.passkey.issuer.SetValue("http://invalid.example.test")
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || !s.menu.passkey.running {
		t.Fatal("expected enrollment validation command")
	}
	s.Update(cmd())
	if s.menu.passkey.running || !strings.Contains(s.menu.passkey.status, "HTTPS") {
		t.Fatal("invalid issuer did not show actionable error")
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if s.menu.passkey != nil || s.cfg.Sharing != before || !s.menu.details {
		t.Fatal("cancel changed sharing or lost the MCP settings selection")
	}
}
