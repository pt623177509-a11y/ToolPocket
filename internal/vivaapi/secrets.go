package vivaapi

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const vaultVersion = 1

// vaultFile is the on-disk encrypted secret store. Entries maps a workspace
// secret account to base64(nonce || AES-GCM ciphertext). Checked records the
// accounts the one-time migration already looked up in the old keychain
// layout, so a missing secret is never looked up again.
type vaultFile struct {
	Version int               `json:"version"`
	Entries map[string]string `json:"entries"`
	Checked []string          `json:"checked,omitempty"`
}

// vaultSecrets implements store.SecretStore with a single keychain master key.
// The key providers are fields so tests can run without the system keychain.
type vaultSecrets struct {
	mu       sync.Mutex
	path     string
	loadKey  func() ([]byte, error)
	storeKey func(key []byte) error

	loaded  bool
	key     []byte
	entries map[string]string
	checked map[string]bool
}

func appSupportPath(name string) string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, "Library", "Application Support")
	}
	return filepath.Join(dir, appName, name)
}

// newAppSecrets returns the vault: a random 32-byte master key in a private
// file beside the encrypted values. Keeping the key out of the keychain avoids
// the per-item password prompts macOS raises whenever a locally rebuilt binary
// has a new code hash.
func newAppSecrets() *vaultSecrets {
	return newVaultSecrets(
		appSupportPath("secrets.vault"),
		func() ([]byte, error) {
			return os.ReadFile(appSupportPath("secrets.key"))
		},
		func(key []byte) error {
			return writePrivateFile(appSupportPath("secrets.key"), key)
		},
	)
}

func newVaultSecrets(path string, loadKey func() ([]byte, error), storeKey func([]byte) error) *vaultSecrets {
	return &vaultSecrets{
		path:     path,
		loadKey:  loadKey,
		storeKey: storeKey,
	}
}

// Get implements store.SecretStore.
func (v *vaultSecrets) Get(account string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.loadLocked(); err != nil {
		return "", err
	}
	if value, ok := v.entries[account]; ok {
		return value, nil
	}
	return "", os.ErrNotExist
}

// Put implements store.SecretStore.
func (v *vaultSecrets) Put(account, value string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.loadLocked(); err != nil {
		return err
	}
	if value == "" {
		delete(v.entries, account)
		v.checked[account] = true
	} else {
		v.entries[account] = value
		delete(v.checked, account)
	}
	return v.saveLocked()
}

// Delete implements store.SecretStore.
func (v *vaultSecrets) Delete(account string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.loadLocked(); err != nil {
		return err
	}
	if _, ok := v.entries[account]; !ok && v.checked[account] {
		return nil
	}
	delete(v.entries, account)
	v.checked[account] = true
	return v.saveLocked()
}

func (v *vaultSecrets) loadLocked() error {
	if v.loaded {
		return nil
	}
	v.entries = map[string]string{}
	v.checked = map[string]bool{}
	if err := v.ensureKeyLocked(); err != nil {
		return err
	}
	data, err := os.ReadFile(v.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil {
		var f vaultFile
		if err := json.Unmarshal(data, &f); err != nil {
			return fmt.Errorf("读取密钥库失败: %w", err)
		}
		if f.Version > vaultVersion {
			return fmt.Errorf("密钥库版本 %d 不受支持", f.Version)
		}
		for account, enc := range f.Entries {
			plain, err := v.decryptLocked(account, enc)
			if err != nil {
				return fmt.Errorf("解密密钥 %s 失败: %w", account, err)
			}
			v.entries[account] = plain
		}
		for _, account := range f.Checked {
			v.checked[account] = true
		}
	}
	v.loaded = true
	return nil
}

func (v *vaultSecrets) ensureKeyLocked() error {
	if v.key != nil {
		return nil
	}
	key, err := v.loadKey()
	if err == nil && len(key) == 32 {
		v.key = key
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil && len(key) != 32 {
		return errors.New("密钥库主密钥长度无效")
	}
	// A vault file with no key must not be overwritten with a fresh key.
	if _, statErr := os.Stat(v.path); statErr == nil {
		return errors.New("缺少密钥库主密钥文件 secrets.key")
	}
	fresh := make([]byte, 32)
	if _, err := rand.Read(fresh); err != nil {
		return err
	}
	if err := v.storeKey(fresh); err != nil {
		return err
	}
	v.key = fresh
	return nil
}

func (v *vaultSecrets) saveLocked() error {
	f := vaultFile{Version: vaultVersion, Entries: make(map[string]string, len(v.entries))}
	for account, value := range v.entries {
		enc, err := v.encryptLocked(account, value)
		if err != nil {
			return err
		}
		f.Entries[account] = enc
	}
	for account := range v.checked {
		f.Checked = append(f.Checked, account)
	}
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return writePrivateFile(v.path, raw)
}

// writePrivateFile atomically writes data readable only by the current user.
func writePrivateFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".vivaapi-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

func (v *vaultSecrets) aeadLocked() (cipher.AEAD, error) {
	block, err := aes.NewCipher(v.key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (v *vaultSecrets) encryptLocked(account, value string) (string, error) {
	gcm, err := v.aeadLocked()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(value), []byte(account))
	return base64.StdEncoding.EncodeToString(sealed), nil
}

func (v *vaultSecrets) decryptLocked(account, encoded string) (string, error) {
	gcm, err := v.aeadLocked()
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("密文长度不足")
	}
	nonce, ciphertext := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, []byte(account))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
