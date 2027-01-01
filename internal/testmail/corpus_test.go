package testmail

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCorpusFixturesValidate(t *testing.T) {
	root := filepath.Join("testdata", "corpus")
	if err := ValidateCorpus(root); err != nil {
		t.Fatalf("ValidateCorpus(%s): %v", root, err)
	}
}

func TestCorpusScenariosCoverPlannedRealisticCases(t *testing.T) {
	scenarios, err := LoadCorpus(filepath.Join("testdata", "corpus"))
	if err != nil {
		t.Fatalf("LoadCorpus: %v", err)
	}
	want := []string{
		"plain-thread",
		"calendly-invite",
		"newsletter-table",
		"receipt-html",
		"malformed-charset",
		"inline-cid-image",
		"long-link-tracking",
		"unsubscribe-headers",
		"remote-html-images",
	}
	for _, name := range want {
		scenario, ok := scenarios[name]
		if !ok {
			t.Fatalf("missing corpus scenario %q", name)
		}
		if len(scenario.Messages) == 0 {
			t.Fatalf("scenario %q has no messages", name)
		}
	}
}

func TestCalendlyLikeCorpusPreservesCalendarShape(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "corpus", "calendly-invite", "invite.eml"))
	if err != nil {
		t.Fatalf("read calendly-like fixture: %v", err)
	}
	text := string(raw)
	for _, want := range []string{"Content-Type: text/calendar", "BEGIN:VCALENDAR", "METHOD:REQUEST", "ATTENDEE", "ORGANIZER"} {
		if !strings.Contains(text, want) {
			t.Fatalf("calendar fixture missing %q", want)
		}
	}
}

func TestCorpusReadsOnlyRegularFilesInScenario(t *testing.T) {
	root := t.TempDir()
	scenario := filepath.Join(root, "demo")
	if err := os.Mkdir(scenario, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(scenario, "message.eml")
	if err := os.WriteFile(file, []byte("Subject: Synthetic\r\n\r\nContent"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadCorpus(root); err != nil || len(got["demo"].Messages) != 1 {
		t.Fatalf("regular fixture: %v", err)
	}
	for _, target := range []string{file, filepath.Join(t.TempDir(), "other.ics")} {
		if target != file {
			if err := os.WriteFile(target, []byte("synthetic"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		link := filepath.Join(scenario, "link.ics")
		if err := os.Symlink(target, link); err != nil {
			t.Skip("symlinks unavailable")
		}
		if _, err := LoadCorpus(root); err == nil {
			t.Error("linked corpus file accepted")
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
	}
}
