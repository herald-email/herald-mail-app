package sshserver

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestSSHRedrawIgnoresDelayedOutputFromPreviousSize(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &sshHarness{width: 80, height: 24, output: &lockedBuffer{}}
		// A pending selection change can arrive before the resize takes effect.
		// Its last byte can precede the actual redraw by more than a quiet period.
		h.output.Write([]byte("┃ > [ Add identity ]"))
		time.AfterFunc(250*time.Millisecond, func() {
			h.output.Write([]byte(ansi.EraseEntireScreen + "┃ > [ Save changes ]"))
		})
		h.waitForRedraw(t, h.width, h.height)
		requireVisibleContains(t, h.currentVisibleFrame(), "┃ > [ Save changes ]")
	})
}
