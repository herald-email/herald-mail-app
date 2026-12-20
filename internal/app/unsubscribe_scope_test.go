package app

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/testmail"
)

const oneClickHeader = "List-Unsubscribe=One-Click"

func subscriptionModel(t *testing.T, raw, post string) *Model {
	t.Helper()
	m := makeSizedModel(t, 80, 18)
	m.accounts = []backend.AccountInfo{
		{SourceID: "home-mail", AccountID: "home", DisplayName: "Home Mail", Address: "home@example.net"},
		{SourceID: "work-mail", AccountID: "work", DisplayName: "Work Mail", Address: "reader@work.example"},
	}
	m.activeSourceID = backend.AllAccountsSourceID
	email := &models.EmailData{SourceID: "work-mail", AccountID: "work", MessageID: "news", Folder: "INBOX", Sender: "Packet Press <updates@packet.example>", Subject: "Newsletter"}
	m.timeline.emails = []*models.EmailData{email}
	m.timeline.selectedEmail = email
	m.timeline.bodyMessageID = email.MessageID
	m.timeline.body = &models.EmailBody{TextPlain: "Mail text", ListUnsubscribe: raw, ListUnsubscribePost: post}
	m.updateTableDimensions(80, 18)
	m.setFocusedPanel(panelPreview)
	return m
}

func TestUnsubscribeScopeReview(t *testing.T) {
	for _, tc := range []struct {
		name, raw, post, method, domain string
		available                       bool
	}{
		{"one click", "<mailto:leave@other.example>, <https://lists.example/leave/SECRET?token=private>", oneClickHeader, "One-click POST", "lists.example", true},
		{"browser", "<http://insecure.example/SECRET>, <https://web.example/leave?token=private>", "", "Open in browser", "web.example", true},
		{"mailto", "<mailto:leave+SECRET@mail.example?subject=private>", "", "Copy mailto", "mail.example", true},
		{"unusable one click", "<http://no-post.example/SECRET>", oneClickHeader, "Unavailable", "HTTPS", false},
		{"missing", "", "", "Unavailable", "List-Unsubscribe", false},
		{"invalid", "<https://reader:SECRET@lists.example/leave>", oneClickHeader, "Unavailable", "HTTPS", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := subscriptionModel(t, tc.raw, tc.post)
			_, cmd := m.Update(keyRunes("u"))
			if cmd != nil || !m.pendingUnsubscribe {
				t.Fatal("expected a review without dispatch")
			}
			for _, size := range [][2]int{{80, 18}, {120, 40}, {60, 15}} {
				m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				view := stripANSI(m.View().Content)
				assertFitsWidth(t, size[0], view)
				for _, want := range []string{"Work Mail", "updates@packet.example", "List scope unknown", tc.method, tc.domain, "Esc"} {
					if !strings.Contains(view, want) {
						t.Errorf("at %v missing %q", size, want)
					}
				}
				for _, secret := range []string{"SECRET", "token=", "private", "Home Mail"} {
					if strings.Contains(view, secret) {
						t.Fatalf("exposed %s in %s", secret, view)
					}
				}
				if got := m.pendingUnsubscribeAction != nil; got != tc.available {
					t.Fatalf("wrong action availability: %v", got)
				}
			}
			if !tc.available {
				if _, cmd := m.Update(keyRunes("y")); cmd != nil {
					t.Fatal("unavailable method returned an action")
				}
			}
			m.Update(keyCode(tea.KeyEscape))
			if m.pendingUnsubscribe || m.pendingUnsubscribeAction != nil || m.timeline.selectedEmail == nil {
				t.Fatal("cancel did not return to reader")
			}
		})
	}
}

func TestUnsubscribeReviewOwnsInput(t *testing.T) {
	m := subscriptionModel(t, "<https://news.example/leave/SECRET>", "")
	m.Update(keyRunes("u"))
	count := 0
	m.pendingUnsubscribeAction = func() tea.Cmd { count++; return nil }
	for _, key := range []string{"?", "/", "w", "h", "y"} {
		m.Update(keyRunes(key))
	}
	view := stripANSI(m.View().Content)
	if !m.showHelp || !strings.Contains(view, "why") || strings.Contains(view, "No Matches") || !strings.Contains(view, "updates@packet.example") {
		t.Errorf("Help did not explain scope or keep target: %s", view)
	}
	m.Update(keyCode(tea.KeyEscape))
	m.Update(keyCode(tea.KeyEscape))
	m.Update(keyCode(tea.KeyF2))
	m.Update(tea.PasteMsg{Content: "y"})
	m.Update(tea.WindowSizeMsg{Width: 50, Height: 15})
	m.Update(keyRunes("y"))
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 18})
	if count != 0 || !m.pendingUnsubscribe || m.showHelp || m.activeTab != tabTimeline {
		t.Fatal("Help or hidden input dispatched an action or changed tab")
	}
	m.Update(keyCode(tea.KeyEscape))
	if count != 0 || m.pendingUnsubscribe || m.focusedPanel != panelPreview {
		t.Fatal("cancel changed the active mail")
	}
}

func TestUnsubscribeReviewFreezesDestination(t *testing.T) {
	m := subscriptionModel(t, "<https://shown.example/unsubscribe/SECRET>", "")
	old := openBrowserFn
	t.Cleanup(func() { openBrowserFn = old })
	var opened []string
	openBrowserFn = func(raw string) error { opened = append(opened, raw); return nil }
	m.Update(keyRunes("u"))
	m.timeline.body.ListUnsubscribe = "<https://changed.example/another>"
	_, cmd := m.Update(keyRunes("y"))
	if cmd == nil {
		t.Fatal("missing confirmed command")
	}
	cmd()
	if len(opened) != 1 || opened[0] != "https://shown.example/unsubscribe/SECRET" {
		t.Fatalf("unexpected browser target: %v", opened)
	}
}

func TestUnsubscribeResultsKeepTokensPrivate(t *testing.T) {
	for _, method := range []string{"url-copied", "mailto-copied", "one-click", "browser-opened"} {
		m := makeSizedModel(t, 80, 18)
		m.Update(UnsubscribeResultMsg{Method: method, URL: "https://lists.example/SECRET"})
		if strings.Contains(m.composeStatus+m.statusMessage, "SECRET") || m.statusMessage == "" || strings.Contains(m.statusMessage, "Unsubscribed") {
			t.Errorf("wrong %s message in Timeline %q / Compose %q", method, m.statusMessage, m.composeStatus)
		}
	}
}

func TestUnsubscribeKnownListAndProfile(t *testing.T) {
	m := subscriptionModel(t, "<mailto:secret@list.example?subject=unsubscribe>", "")
	m.timeline.body.ListID = "=?UTF-8?Q?Weekly_systems_digest?= <systems.packetpress.example>"
	if err := m.keyboard.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  timeline:\n    normal:\n      v: mail.unsubscribe_confirm\n      V: mail.unsubscribe_immediate\n      B: mail.hide_future\n  global:\n    normal:\n      f7: help.open\n")); err != nil {
		t.Fatal(err)
	}
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	got := stripANSI(m.View().Content)
	for _, want := range []string{"v unsubscribe", "V now", "no prompt", "B hide future mail"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s hint", want)
		}
	}
	m.Update(keyRunes("v"))
	if got := stripANSI(m.View().Content); !strings.Contains(got, "Weekly systems digest") || !strings.Contains(got, "F7") || !strings.Contains(got, "B ") {
		t.Error("missing list or profile keys")
	}
	m.Update(keyCode(tea.KeyF7))
	if !m.showHelp || strings.Contains(stripANSI(m.renderShortcutHelpPanel()), "switch tabs") {
		t.Fatal("prompt must own Help")
	}
}

func TestUnsubscribeLongSenderAndDestination(t *testing.T) {
	domain := strings.Repeat("mail.", 14) + "owner.example"
	m := subscriptionModel(t, "<https://"+domain+"/SECRET>", oneClickHeader)
	m.timeline.selectedEmail.Sender = strings.Repeat("Big Friendly Name ", 5) + "<news@press.example>"
	m.timeline.body.ListID = "Research & Development <news.press.example>"
	m.Update(keyRunes("u"))
	for _, size := range [][2]int{{80, 18}, {60, 18}, {60, 15}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		view := stripANSI(m.View().Content)
		assertFitsWidth(t, size[0], view)
		for _, s := range []string{"reader@work.example", "news@press.example", "Research & Development", "owner.example", "Esc Cancel"} {
			if !strings.Contains(view, s) {
				t.Errorf("%v missing %q", size, s)
			}
		}
	}
}

func TestUnsubscribeDispatchUsesReviewedMethod(t *testing.T) {
	var copied, opened string
	oldCopy, oldOpen := copyUnsubscribeLink, openBrowserFn
	t.Cleanup(func() { copyUnsubscribeLink, openBrowserFn = oldCopy, oldOpen })
	copyUnsubscribeLink = func(link string) error { copied = link; return nil }
	openBrowserFn = func(link string) error { opened = link; return nil }
	for _, tc := range []struct{ raw, method, target string }{
		{"<mailto:leave+unique@list.example?subject=please%20stop>", "mailto-copied", "mailto:leave+unique@list.example?subject=please%20stop"},
		{"<mailto:leave@example.org>, <https://web.example/leave?id=unique,part2>", "browser-opened", "https://web.example/leave?id=unique,part2"},
	} {
		m := subscriptionModel(t, tc.raw, "")
		m.Update(keyRunes("u"))
		if copied != "" || opened != "" {
			t.Fatal("early dispatch")
		}
		_, cmd := m.Update(keyRunes("y"))
		if cmd == nil {
			t.Fatal("missing command")
		}
		result := cmd().(UnsubscribeResultMsg)
		if result.Method != tc.method || opened+copied != tc.target {
			t.Fatalf("unexpected route %s", result.Method)
		}
		opened, copied = "", ""
	}
}

func TestVirtualLabUnsubscribeReviewNeverDispatches(t *testing.T) {
	for _, tc := range []struct{ key, scope, method string }{
		{"one-click", "Herald Digest", "One-click POST"},
		{"mailto", "List scope unknown", "Copy mailto"},
		{"no-header", "List scope unknown", "Unavailable"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			email, body := fetchScenarioPreviewBodyByKey(t, testmail.ScenarioUnsubscribeHeaders, tc.key)
			m := newVirtualLabPreviewModelForEmail(t, email, body, 80, 18)
			m.fromAddress = testmail.DefaultAliceAddress
			for _, cancel := range []tea.KeyPressMsg{keyRunes("n"), keyCode(tea.KeyEscape)} {
				for _, key := range []tea.KeyPressMsg{keyRunes("u"), keyRunes("?"), keyRunes("/"), keyRunes("w"), keyRunes("h"), keyRunes("y"), keyCode(tea.KeyEscape), keyCode(tea.KeyEscape)} {
					if _, cmd := m.handleKeyMsg(key); cmd != nil {
						t.Fatalf("key %s dispatched a command", key.String())
					}
				}
				view := stripANSI(m.View().Content)
				for _, want := range []string{tc.scope, tc.method, testmail.DefaultAliceAddress, "Esc"} {
					if !strings.Contains(view, want) {
						t.Errorf("missing %q in %s", want, view)
					}
				}
				if _, cmd := m.handleKeyMsg(cancel); cmd != nil || m.pendingUnsubscribe || m.timeline.selectedEmail != email || m.unsubscribeCtx != nil {
					t.Fatal("cancel dispatched or discarded mail")
				}
			}
		})
	}
}

func TestUnsubscribeDisclosesBrowserFallback(t *testing.T) {
	m := subscriptionModel(t, "<http://web.example/leave>, <mailto:leave+SECRET@other.example>", "")
	oldCopy, oldOpen := copyUnsubscribeLink, openBrowserFn
	t.Cleanup(func() { copyUnsubscribeLink, openBrowserFn = oldCopy, oldOpen })
	var copied string
	copyUnsubscribeLink = func(s string) error { copied = s; return nil }
	openBrowserFn = func(string) error { return errors.New("no browser") }
	m.Update(keyRunes("u"))
	for _, size := range [][2]int{{80, 18}, {60, 15}, {120, 40}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		view := stripANSI(m.View().Content)
		for _, want := range []string{"web.example", "Copy mailto", "other.example", "Esc Cancel"} {
			if !strings.Contains(view, want) {
				t.Errorf("%v missing %q", size, want)
			}
		}
		if strings.Contains(view, "SECRET") || copied != "" {
			t.Fatal("leaked or dispatched early")
		}
	}
	_, cmd := m.Update(keyRunes("y"))
	if cmd == nil {
		t.Fatal("no command")
	}
	if result := cmd().(UnsubscribeResultMsg); result.Method != "mailto-copied" || copied != "mailto:leave+SECRET@other.example" {
		t.Fatal("fallback changed")
	}
}

type unsubscribeHistoryBackend struct{ stubBackend }

func (*unsubscribeHistoryBackend) IsUnsubscribedSender(string) (bool, error) { return true, nil }
func TestUnsubscribeHistoryDoesNotClaimSuccess(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	m.backend = &unsubscribeHistoryBackend{}
	m.Update(NewEmailsMsg{Emails: []*models.EmailData{{MessageID: "another", Sender: "news@example.org"}}, Folder: "INBOX"})
	if !strings.Contains(m.statusMessage, "unsubscribe action") || !strings.Contains(m.statusMessage, "news@example.org") {
		t.Fatalf("an earlier clipboard action cannot prove removal: %q", m.statusMessage)
	}
}

func TestUnsubscribeFullScreenFeedback(t *testing.T) {
	m := subscriptionModel(t, "<mailto:leave@example.org>", "")
	m.Update(keyRunes("z"))
	if !m.timeline.fullScreen {
		t.Fatal("no full screen")
	}
	m.Update(keyRunes("u"))
	view := stripANSI(m.View().Content)
	if !m.pendingUnsubscribe || !strings.Contains(view, "Esc Cancel") || strings.Contains(view, "exit full-screen") {
		t.Error("stale full screen controls during review")
	}
	for _, key := range []string{"?", "/", "w", "h", "y"} {
		m.Update(keyRunes(key))
	}
	if help := stripANSI(m.View().Content); !strings.Contains(help, "updates@packet.example") || !strings.Contains(help, "esc: clear") {
		t.Error("full-screen Help lost the target or search escape")
	}
	m.Update(keyCode(tea.KeyEscape))
	m.Update(keyCode(tea.KeyEscape))
	m.Update(keyCode(tea.KeyEscape))
	for _, r := range []UnsubscribeResultMsg{{Method: "one-click"}, {Method: "browser-opened"}, {Method: "mailto-copied"}, {Method: "url-copied"}, {Err: errors.New("could not copy unsubscribe link")}} {
		m.Update(r)
		got := stripANSI(m.View().Content)
		if !strings.Contains(got, m.statusMessage) || !strings.Contains(got, "exit") {
			t.Fatalf("full screen lost %q or exit", m.statusMessage)
		}
	}
}
