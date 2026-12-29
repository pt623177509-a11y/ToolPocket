package elk

import (
	"encoding/hex"
	"testing"
)

// TestSM4MatchesHutool pins the ciphertext to what Java's
// PasswordEncryptUtil.encrypt produces (Hutool SmUtil.sm4, ECB/PKCS7, hex).
func TestSM4MatchesHutool(t *testing.T) {
	key := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	cases := []struct{ plain, want string }{
		{"hello", "21e3e7d10f70c629cd426a211e4fdf65"},
		{"密码123", "a34eed18ce9eb9487c8e643835300403"},
	}
	for _, tc := range cases {
		got, err := SM4EncryptHex(tc.plain, key)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Fatalf("SM4EncryptHex(%q) = %s, want %s", tc.plain, got, tc.want)
		}
		back, err := SM4DecryptHex(got, key)
		if err != nil {
			t.Fatal(err)
		}
		if back != tc.plain {
			t.Fatalf("SM4DecryptHex(%q) = %q, want %q", got, back, tc.plain)
		}
	}
}

func TestSM4StandardVector(t *testing.T) {
	key, _ := hex.DecodeString("0123456789abcdeffedcba9876543210")
	plain, _ := hex.DecodeString("0123456789abcdeffedcba9876543210")
	rk, err := sm4RoundKeys(key)
	if err != nil {
		t.Fatal(err)
	}
	sm4CryptBlock(&rk, plain)
	if got := hex.EncodeToString(plain); got != "681edf34d206965e86b3e94f536e4246" {
		t.Fatalf("standard vector = %s", got)
	}
}

func TestSM4Errors(t *testing.T) {
	if _, err := SM4EncryptHex("x", []byte("short")); err == nil {
		t.Fatal("short key should fail")
	}
	if _, err := SM4DecryptHex("zz", []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}); err == nil {
		t.Fatal("invalid hex should fail")
	}
	key := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	if _, err := SM4DecryptHex("00112233445566778899aabbccddeeff", key); err == nil {
		t.Fatal("wrong padding should fail")
	}
}
