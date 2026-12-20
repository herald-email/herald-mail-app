package memory

import "testing"

func TestMemoryMatchesParticipantEmail(t *testing.T) {
	const email = "bo@herald.test"
	for _, tc := range []struct {
		person string
		match  bool
	}{
		{" BO@herald.test ", true},
		{"Bo Park <bo@herald.test>", true},
		{"Bo Park", false},
		{"Bo Park <bo@other.test>", false},
		{"robo@herald.test", false},
		{"bo@herald.test.invalid", false},
		{"bo+unlinked@herald.test", false},
		{"bo@herald.test <bob@herald.test>", false},
	} {
		t.Run(tc.person, func(t *testing.T) {
			item := Memory{
				People:   []string{"Bob Park", tc.person},
				Summary:  "Mentioned " + email,
				Evidence: []Evidence{{Snippet: email}},
			}
			if got := MemoryMatches(item, Query{ParticipantEmail: email}); got != tc.match {
				t.Errorf("participant match = %t, want %t", got, tc.match)
			}
			if !MemoryMatches(item, Query{People: []string{email}}) {
				t.Error("ordinary People search lost text matches")
			}
		})
	}
}
