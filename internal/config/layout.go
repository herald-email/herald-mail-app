package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/herald-email/herald-mail-app/internal/storageguard"
	"gopkg.in/yaml.v3"
)

// LayoutPreferences belong to a profile but are separate from account data.
// A reader shortcut must never resave credentials or an old consent decision.
type LayoutPreferences struct {
	Mode        string `yaml:"mode"`
	Attachments string `yaml:"attachments"`
}

func (p LayoutPreferences) normalized() (LayoutPreferences, error) {
	switch p.Mode {
	case "", "auto":
		p.Mode = "auto"
	case "compact", "comfortable":
	default:
		return LayoutPreferences{}, errors.New("invalid layout mode")
	}
	switch p.Attachments {
	case "", "auto":
		p.Attachments = "auto"
	case "folded", "expanded":
	default:
		return LayoutPreferences{}, errors.New("invalid attachment layout")
	}
	return p, nil
}

// LoadLayout does not create a file on first launch or during an automatic resize.
func LoadLayout(profile string) (LayoutPreferences, error) {
	var prefs LayoutPreferences
	if profile == "" {
		return prefs, nil
	}
	path := profile + ".layout.yaml"
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return prefs, nil
	}
	if err != nil {
		return prefs, err
	}
	const maxLayoutBytes = 4096
	if !info.Mode().IsRegular() || info.Size() > maxLayoutBytes {
		return prefs, errors.New("invalid layout file")
	}
	file, err := os.OpenInRoot(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return prefs, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return prefs, err
	}
	if !os.SameFile(info, opened) {
		return prefs, errors.New("layout file changed during load")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxLayoutBytes+1))
	if len(data) > maxLayoutBytes {
		return prefs, errors.New("invalid layout file")
	}
	if err != nil {
		return prefs, err
	}
	if err := yaml.Unmarshal(data, &prefs); err != nil {
		return LayoutPreferences{}, fmt.Errorf("read layout: %w", err)
	}
	return prefs.normalized()
}

func (p LayoutPreferences) Save(profile string) error {
	if profile == "" {
		return errors.New("no profile path")
	}
	path := profile + ".layout.yaml"
	if err := storageguard.Check(filepath.Dir(path)); err != nil {
		return err
	}
	prefs, err := p.normalized()
	if err != nil {
		return err
	}
	data, err := yaml.Marshal(prefs)
	if err != nil {
		return err
	}
	return writePrivateConfigData(path, data)
}
