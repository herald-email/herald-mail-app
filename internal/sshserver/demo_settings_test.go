package sshserver

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/app"
	"github.com/herald-email/herald-mail-app/internal/config"
)

func TestSSHSessionDemoSettingsNeverWriteProfiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "demo-config.yaml")
	const old = "vendor: protonmail\n"
	if err := os.WriteFile(path, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	model, _ := newSessionModel(nil, sshServerOptions{DemoMode: true, Config: &config.Config{}, ResolvedConfig: path})
	next := &config.Config{}
	next.AI.Provider = "disabled"
	model.Update(app.SettingsSavedMsg{Config: next})
	data, err := os.ReadFile(path)
	if err != nil || string(data) != old {
		t.Fatal("SSH demo saved settings over an existing profile")
	}
}
