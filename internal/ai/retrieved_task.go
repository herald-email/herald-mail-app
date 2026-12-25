package ai

import (
	"encoding/json"
	"github.com/herald-email/herald-mail-app/internal/aipolicy"
)

// RetrievedTask keeps instructions in the system role and serializes data
// separately. Reject flagged fields before the model receives them.
func RetrievedTask(instruction string, fields map[string]string) ([]ChatMessage, error) {
	for _, value := range fields {
		if err := aipolicy.CheckRetrieved(value); err != nil {
			return nil, err
		}
	}
	body, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	return []ChatMessage{{Role: "system", Content: instruction + " " + aipolicy.UntrustedInstruction}, {Role: "user", Content: string(body)}}, nil
}
