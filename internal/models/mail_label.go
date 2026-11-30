package models

// MailLabel is a provider-owned user label, independent of AI classification.
type MailLabel struct {
	ID      string
	Name    string
	Applied bool
}
