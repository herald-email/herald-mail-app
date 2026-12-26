package app

import (
	"context"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/passkey"
)

const passkeyEnrollmentAction = "mcp-passkey"

type passkeySettingsFlow struct {
	issuer  textinput.Model
	cancel  context.CancelFunc
	running bool
	status  string
}

type passkeyEnrollmentFinishedMsg struct {
	flow *passkeySettingsFlow
	err  error
}

func (s *Settings) openPasskeyEnrollment() tea.Cmd {
	input := textinput.New()
	input.Prompt = ""
	input.Placeholder = "https://auth.example.com/realms/herald"
	input.CharLimit = 512
	styles := input.Styles()
	styles.Cursor.Blink = false
	input.SetStyles(styles)
	flow := &passkeySettingsFlow{issuer: input}
	s.menu.passkey = flow
	return flow.issuer.Focus()
}

func (s *Settings) updatePasskeyEnrollment(msg tea.Msg) tea.Cmd {
	flow := s.menu.passkey
	if result, ok := msg.(passkeyEnrollmentFinishedMsg); ok {
		if result.flow != flow {
			return nil
		}
		flow.running = false
		flow.cancel()
		if result.err != nil {
			flow.status = result.err.Error()
		} else {
			flow.status = "Passkey enrollment confirmed."
		}
		return flow.issuer.Focus()
	}
	if key, ok := msg.(tea.KeyPressMsg); ok {
		switch key.Code {
		case tea.KeyEscape:
			if flow.running {
				flow.cancel()
			}
			s.menu.passkey = nil
			return nil
		case tea.KeyEnter, tea.KeyKpEnter:
			if flow.running {
				return nil
			}
			issuer := strings.TrimSpace(flow.issuer.Value())
			if issuer == "" {
				flow.status = "Enter your HTTPS Keycloak realm issuer."
				return nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			flow.cancel = cancel
			flow.running = true
			flow.issuer.Blur()
			flow.status = "Waiting for the browser. Sign in with an existing passkey and enroll the new credential."
			options := passkey.Options{Issuer: issuer, ClientID: passkey.DefaultClientID, Port: passkey.DefaultPort}
			return func() tea.Msg {
				defer cancel()
				return passkeyEnrollmentFinishedMsg{flow: flow, err: passkey.Enroll(ctx, options)}
			}
		}
	}
	if flow.running {
		return nil
	}
	var cmd tea.Cmd
	flow.issuer, cmd = flow.issuer.Update(msg)
	return cmd
}

func (s *Settings) renderPasskeyEnrollment(width int) []string {
	flow := s.menu.passkey
	input := flow.issuer
	input.SetWidth(max(1, width-2))
	lines := []string{
		defaultTheme.Setup.Title.Style().Render("Enroll passkey"),
		"",
		"OAuth issuer (HTTPS Keycloak realm)",
		input.View(),
		"",
	}
	lines = append(lines, wrapLines("Register a new 1Password or FIDO2 security key in your browser. Requires the enrollment-only client herald-enrollment and callback port 18766.", width)...)
	if flow.status != "" {
		lines = append(lines, "")
		lines = append(lines, wrapLines(flow.status, width)...)
	}
	return lines
}
