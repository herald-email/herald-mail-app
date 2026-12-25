package storageguard

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnverifiedStorageRequiresExplicitRiskAcceptance(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "missing", "cache.db")
	denied := func(os.FileInfo) bool { return false }
	for _, value := range []string{"", "0", "true", "yes"} {
		t.Setenv(AcceptRiskEnv, value)
		if err := check(path, denied); !errors.Is(err, ErrUnverified) {
			t.Errorf("unverified accepted for %q: %v", value, err)
		}
	}
	if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
		t.Error("preflight allocated sensitive storage")
	}
	t.Setenv(AcceptRiskEnv, "1")
	if err := check(path, denied); err != nil {
		t.Fatal(err)
	}
	t.Setenv(AcceptRiskEnv, "")
	if err := check(path, denied); !errors.Is(err, ErrUnverified) {
		t.Error("risk acceptance leaked into later runs")
	}
}

func TestStorageResolvesActualVolumeAndRejectsBrokenLinks(t *testing.T) {
	t.Setenv(AcceptRiskEnv, "")
	root, target := t.TempDir(), t.TempDir()
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	verified := func(actual os.FileInfo) bool { return os.SameFile(info, actual) }
	if err := check(filepath.Join(link, "new", "db"), verified); err != nil {
		t.Fatal(err)
	}
	if err := check(filepath.Join(root, "new"), verified); !errors.Is(err, ErrUnverified) {
		t.Errorf("accepted an unprotected volume: %v", err)
	}
	always := func(os.FileInfo) bool { return true }
	if err := check(link+"/../file", always); !errors.Is(err, ErrUnverified) {
		t.Error("accepted ambiguous path")
	}
	if err := os.Symlink(filepath.Join(target, "unavailable"), filepath.Join(root, "broken")); err != nil {
		t.Fatal(err)
	}
	if err := check(filepath.Join(root, "broken", "new"), always); !errors.Is(err, ErrUnverified) {
		t.Error("accepted dangling storage link")
	}
}

func TestStorageRequiresCompletedFileVault(t *testing.T) {
	if !fileVaultEnabled([]byte("FileVault is On.\n"), nil) {
		t.Fatal("completed startup encryption rejected")
	}
	for _, output := range []string{"", "FileVault is Off.", "FileVault is On.\nEncryption in progress: 30%", "FileVault is On.\nDecryption in progress"} {
		if fileVaultEnabled([]byte(output), nil) {
			t.Fatalf("accepted %q", output)
		}
	}
	if fileVaultEnabled([]byte("FileVault is On."), errors.New("failed")) {
		t.Fatal("ignored command failure")
	}
}

func TestStorageRequiresAllLinuxBackingsProtected(t *testing.T) {
	root := t.TempDir()
	write := func(node, uuid string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(node, "dm"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(node, "dm", "uuid"), []byte(uuid+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if protectedDevice(root, 0) {
		t.Fatal("accepted unknown filesystem")
	}
	write(root, "LVM-opaque")
	for _, name := range []string{"a", "b"} {
		write(filepath.Join(root, "slaves", name), "CRYPT-LUKS2-"+strings.Repeat("a", 32)+"-data")
	}
	if !protectedDevice(root, 0) {
		t.Fatal("protected logical volume rejected")
	}
	child := filepath.Join(root, "slaves", "a")
	for _, bad := range []string{"", "CRYPT-LUKS2-", "CRYPT-PLAIN-key", "LVM-opaque"} {
		write(child, bad)
		if protectedDevice(root, 0) {
			t.Errorf("accepted unknown backing %q", bad)
		}
	}
	write(child, "CRYPT-LUKS1-"+strings.Repeat("b", 32)+"-data")
	if !protectedDevice(root, 0) {
		t.Fatal("LUKS1 mapping rejected")
	}
}

func TestVerifyIgnoresStorageRiskAcceptance(t *testing.T) {
	t.Setenv(AcceptRiskEnv, "1")
	ambiguous := t.TempDir() + "/../other"
	if Check(ambiguous) != nil || !errors.Is(Verify(ambiguous), ErrUnverified) {
		t.Fatal("risk acceptance must apply only to the launch check")
	}
}

func TestOpenRegularResolvesSelectedFileAndRejectsDirectory(t *testing.T) {
	t.Setenv(AcceptRiskEnv, "1")
	profile := filepath.Join(t.TempDir(), "profile.yaml")
	if err := os.WriteFile(profile, []byte("synthetic profile"), 0600); err != nil {
		t.Fatal(err)
	}
	selected := filepath.Join(t.TempDir(), "selected.yaml")
	if err := os.Symlink(profile, selected); err != nil {
		t.Fatal(err)
	}
	file, err := OpenRegular(selected)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		t.Fatal("expected the selected profile")
	}
	if file, err := OpenRegular(filepath.Dir(profile)); err == nil {
		file.Close()
		t.Fatal("opened directory as profile")
	}
}
