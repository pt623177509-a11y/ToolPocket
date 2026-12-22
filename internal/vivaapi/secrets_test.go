package vivaapi

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeKeyFile struct {
	key    []byte
	stores int
}

func (k *fakeKeyFile) vault(t *testing.T, dir string) *vaultSecrets {
	t.Helper()
	return newVaultSecrets(
		filepath.Join(dir, "secrets.vault"),
		func() ([]byte, error) {
			if k.key == nil {
				return nil, os.ErrNotExist
			}
			return k.key, nil
		},
		func(key []byte) error {
			k.stores++
			k.key = append([]byte(nil), key...)
			return nil
		},
	)
}

func TestVaultEncryptsAtRestAndReuses(t *testing.T) {
	dir := t.TempDir()
	kc := &fakeKeyFile{}
	v := kc.vault(t, dir)
	if err := v.Put("env:prod:TOKEN", "tok-secret-value"); err != nil {
		t.Fatal(err)
	}
	if kc.stores != 1 || len(kc.key) != 32 {
		t.Fatalf("master key stores=%d len=%d", kc.stores, len(kc.key))
	}
	raw, err := os.ReadFile(filepath.Join(dir, "secrets.vault"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "tok-secret-value") {
		t.Fatalf("vault file leaks plaintext secrets: %s", raw)
	}
	info, err := os.Stat(filepath.Join(dir, "secrets.vault"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("vault mode = %v, %v", info.Mode().Perm(), err)
	}

	v2 := kc.vault(t, dir)
	if got, err := v2.Get("env:prod:TOKEN"); err != nil || got != "tok-secret-value" {
		t.Fatalf("reloaded get = %q, %v", got, err)
	}
	if _, err := v2.Get("env:missing"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing err = %v", err)
	}
	if err := v2.Put("env:prod:TOKEN", "tok-new"); err != nil {
		t.Fatal(err)
	}
	if err := v2.Delete("env:test:TOKEN"); err != nil {
		t.Fatal(err)
	}
	v3 := kc.vault(t, dir)
	if got, err := v3.Get("env:prod:TOKEN"); err != nil || got != "tok-new" {
		t.Fatalf("updated get = %q, %v", got, err)
	}
	if kc.stores != 1 {
		t.Fatalf("key regenerated %d times", kc.stores)
	}
	raw, _ = os.ReadFile(filepath.Join(dir, "secrets.vault"))
	if strings.Contains(string(raw), "tok-new") || strings.Contains(string(raw), "tok-secret-value") {
		t.Fatalf("vault leaks updated plaintext")
	}
}

func TestVaultMissingKeyDoesNotOverwriteVault(t *testing.T) {
	dir := t.TempDir()
	kc := &fakeKeyFile{}
	v := kc.vault(t, dir)
	if err := v.Put("a", "x"); err != nil {
		t.Fatal(err)
	}
	// Lose the key while the vault remains: a fresh key must not be generated.
	missing := &fakeKeyFile{}
	v2 := missing.vault(t, dir)
	if _, err := v2.Get("a"); err == nil {
		t.Fatal("opened vault without its key")
	}
	if missing.stores != 0 {
		t.Fatalf("generated a replacement key for an existing vault")
	}
}

func TestAppSecretsUsesPrivateKeyFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	v := newAppSecrets()
	if err := v.Put("env:prod:TOKEN", "file-key-secret"); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(home, "Library", "Application Support", appName, "secrets.key")
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("key file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("key mode = %v", info.Mode().Perm())
	}
	if key, _ := os.ReadFile(keyPath); len(key) != 32 || strings.Contains(string(key), "file-key-secret") {
		t.Fatalf("key file wrong: len=%d", len(key))
	}
	reloaded := newAppSecrets()
	if got, err := reloaded.Get("env:prod:TOKEN"); err != nil || got != "file-key-secret" {
		t.Fatalf("reloaded get = %q, %v", got, err)
	}
}
