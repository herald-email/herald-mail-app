package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLayoutFileIsPrivateAndScoped(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "work.yaml")
	p := LayoutPreferences{Mode: "comfortable", Attachments: "folded"}
	if err := p.Save(profile); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(profile + ".layout.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode: %v", info.Mode())
	}
	if loaded, err := LoadLayout(profile); err != nil || loaded != p {
		t.Fatalf("round trip: %+v %v", loaded, err)
	}
	if loaded, err := LoadLayout(profile + ".other"); err != nil || loaded != (LayoutPreferences{}) {
		t.Fatalf("separate profile: %+v %v", loaded, err)
	}
	if err := (LayoutPreferences{Mode: "invalid"}).Save(profile); err == nil {
		t.Fatal("invalid saved")
	}
	if loaded, err := LoadLayout(profile); err != nil || loaded != p {
		t.Fatal("previous version not retained")
	}
	if err := os.WriteFile(profile+".layout.yaml", []byte("attachments: unexpected\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if loaded, err := LoadLayout(profile); err == nil || loaded != (LayoutPreferences{}) {
		t.Fatalf("bad enum: %+v %v", loaded, err)
	}
}
