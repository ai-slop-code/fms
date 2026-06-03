package crypto

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

var testParams = Argon2Params{MemoryKiB: 8, Iterations: 1, Parallelism: 1}

func TestHashPasswordRoundTrip(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple", testParams)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}

	ok, err := VerifyPassword(hash, "correct horse battery staple")
	if err != nil {
		t.Fatalf("VerifyPassword: %v", err)
	}
	if !ok {
		t.Fatalf("VerifyPassword: got false want true for correct password")
	}

	ok, err = VerifyPassword(hash, "wrong password")
	if err != nil {
		t.Fatalf("VerifyPassword (wrong): %v", err)
	}
	if ok {
		t.Fatalf("VerifyPassword: got true want false for wrong password")
	}
}

func TestWrapUnwrapDEK(t *testing.T) {
	kek := bytes.Repeat([]byte{0x11}, 32)
	dek, err := GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}

	wrapped, err := WrapDEK(kek, dek)
	if err != nil {
		t.Fatalf("WrapDEK: %v", err)
	}
	got, err := UnwrapDEK(kek, wrapped)
	if err != nil {
		t.Fatalf("UnwrapDEK: %v", err)
	}
	if !bytes.Equal(got, dek) {
		t.Fatalf("UnwrapDEK: got %x want %x", got, dek)
	}

	wrongKEK := bytes.Repeat([]byte{0x22}, 32)
	if _, err := UnwrapDEK(wrongKEK, wrapped); err == nil {
		t.Fatalf("UnwrapDEK with wrong kek: got nil error, want failure")
	}
}

func TestEncryptDecryptFileMultiChunk(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "plain.bin")
	enc := filepath.Join(dir, "cipher.enc")
	dec := filepath.Join(dir, "roundtrip.bin")

	// Larger than the 64KiB chunk size to exercise multi-chunk handling.
	plain := bytes.Repeat([]byte("the quick brown fox 0123456789 "), 9000)
	if err := os.WriteFile(src, plain, 0o600); err != nil {
		t.Fatalf("write src: %v", err)
	}

	dek, err := GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}

	if err := EncryptFile(dek, src, enc); err != nil {
		t.Fatalf("EncryptFile: %v", err)
	}

	ciphertext, err := os.ReadFile(enc)
	if err != nil {
		t.Fatalf("read enc: %v", err)
	}
	if bytes.Contains(ciphertext, []byte("the quick brown fox")) {
		t.Fatalf("ciphertext contains plaintext")
	}

	if err := DecryptFile(dek, enc, dec); err != nil {
		t.Fatalf("DecryptFile: %v", err)
	}
	got, err := os.ReadFile(dec)
	if err != nil {
		t.Fatalf("read dec: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("round trip mismatch: got %d bytes want %d bytes", len(got), len(plain))
	}
}

func TestDecryptFileTamperFails(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "plain.bin")
	enc := filepath.Join(dir, "cipher.enc")
	dec := filepath.Join(dir, "out.bin")

	if err := os.WriteFile(src, []byte("sensitive financial data"), 0o600); err != nil {
		t.Fatalf("write src: %v", err)
	}
	dek, err := GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}
	if err := EncryptFile(dek, src, enc); err != nil {
		t.Fatalf("EncryptFile: %v", err)
	}

	ciphertext, err := os.ReadFile(enc)
	if err != nil {
		t.Fatalf("read enc: %v", err)
	}
	// Flip a byte in the last chunk's ciphertext (past the header).
	ciphertext[len(ciphertext)-1] ^= 0xFF
	if err := os.WriteFile(enc, ciphertext, 0o600); err != nil {
		t.Fatalf("write tampered enc: %v", err)
	}

	if err := DecryptFile(dek, enc, dec); err == nil {
		t.Fatalf("DecryptFile on tampered file: got nil error, want GCM auth failure")
	}
}

func TestDecodeMasterKey(t *testing.T) {
	if _, err := DecodeMasterKey("not-base64-!!"); err == nil {
		t.Fatalf("DecodeMasterKey: expected error for invalid base64")
	}
	if _, err := DecodeMasterKey("c2hvcnQ="); err == nil {
		t.Fatalf("DecodeMasterKey: expected error for wrong length")
	}
}
