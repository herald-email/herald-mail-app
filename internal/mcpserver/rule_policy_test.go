package mcpserver

import (
	"github.com/herald-email/herald-mail-app/internal/models"
	"strings"
	"testing"
)

func TestMCPRuleRequiresHumanReview(t *testing.T) {
	c := newScopedMutationTestMCP(t)
	s := newConsentedTestMCPServer(c, nil)
	callVirtualLabTool(t, s, 1, "add_rule", map[string]any{"trigger_type": "category", "trigger_value": "spam", "actions": `[{"type":"delete"},{"type":"webhook","webhook_url":"https://example.test/"}]`})
	rows, err := c.GetAllRules()
	if err != nil || len(rows) != 1 || rows[0].Enabled {
		t.Error("proposed rule not saved disabled")
	}
	if err := c.SaveRule(&models.Rule{Enabled: true, Name: "test", TriggerType: models.TriggerSender, TriggerValue: "test", Actions: []models.RuleAction{{Type: models.ActionWebhook, WebhookURL: "https://example.test/private-canary", Headers: map[string]string{"Authorization": "private-canary"}}, {Type: models.ActionCommand, Command: "private-canary"}}}); err != nil {
		t.Fatal(err)
	}
	got := callVirtualLabTool(t, s, 2, "list_rules", map[string]any{})
	if strings.Contains(got, "private-canary") || !strings.Contains(got, "webhook") {
		t.Error("list_rules must expose action types without private details")
	}
}
