package config

import (
	"testing"

	"gopkg.in/yaml.v3"
)

func TestLegacyBridgeTrustSurvivesAccountExpansion(t *testing.T) {
	var cfg Config
	if err := yaml.Unmarshal([]byte("vendor: protonmail\nbridge_certificate: /example/bridge.pem\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	cfg.ApplyVendorPreset()
	cfg.Sources = cfg.ExplicitSourcesForEdit()
	if len(cfg.Sources) != 1 || cfg.Sources[0].Provider != "protonmail" {
		t.Fatal("account expansion dropped the Bridge provider")
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var saved Config
	if err := yaml.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.BridgeCertificate != "/example/bridge.pem" || saved.NormalizedSources()[0].Provider != "protonmail" {
		t.Fatal("reloading the expanded profile lost Bridge trust")
	}
	cfg.Vendor = "imap"
	cfg.Sources = nil
	if cfg.NormalizedSources()[0].Provider != "imap" {
		t.Fatal("generic local IMAP inherited Bridge trust")
	}
}
