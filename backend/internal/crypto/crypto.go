// Package crypto holds all of FMS's cryptographic primitives: Argon2id password
// hashing, KEK/DEK key wrapping, and chunked AES-256-GCM whole-file encryption
// of the per-tenant SQLite databases. It imports nothing else from internal/
// (Architecture §3); callers pass keys and parameters in explicitly.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/crypto/argon2"
)

// keyLen is the byte length of both the master KEK and a per-tenant DEK.
const keyLen = 32

// File-encryption format constants. The on-disk layout is:
//
//	magic[4]="FMS1" | version[1] | chunkSize[4 BE]
//	then, repeated until EOF: nonce[12] | ctLen[4 BE] | ciphertext(ctLen)
//
// Each chunk is sealed independently with AES-256-GCM and a fresh random nonce,
// so a large database never has to fit a single GCM message (Architecture §5.2).
const (
	fileMagic    = "FMS1"
	fileVersion  = 1
	chunkSize    = 64 * 1024
	gcmNonceSize = 12
)

var (
	// ErrInvalidMasterKey is returned when FMS_MASTER_KEY is absent, not valid
	// base64, or not exactly 32 bytes once decoded.
	ErrInvalidMasterKey = errors.New("master key must be base64-encoded 32 bytes")
	// ErrInvalidHash is returned when a stored password hash is malformed.
	ErrInvalidHash = errors.New("invalid password hash")
	// ErrBadFileFormat is returned when an encrypted file's header is unrecognised.
	ErrBadFileFormat = errors.New("unrecognised encrypted file format")
)

// Argon2Params holds the tunable Argon2id cost parameters. They are read from
// configuration and surfaced via env vars (FMS_ARGON2_*).
type Argon2Params struct {
	MemoryKiB   uint32
	Iterations  uint32
	Parallelism uint8
}

// DecodeMasterKey decodes and length-validates a base64-encoded master KEK.
func DecodeMasterKey(b64 string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil {
		return nil, ErrInvalidMasterKey
	}
	if len(key) != keyLen {
		return nil, ErrInvalidMasterKey
	}
	return key, nil
}

// HashPassword hashes pw with Argon2id and returns an encoded PHC-format string
// that embeds the parameters and salt, so VerifyPassword needs only the hash.
func HashPassword(pw string, p Argon2Params) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generating salt: %w", err)
	}
	key := argon2.IDKey([]byte(pw), salt, p.Iterations, p.MemoryKiB, p.Parallelism, keyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		p.MemoryKiB, p.Iterations, p.Parallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	), nil
}

// VerifyPassword reports whether pw matches the encoded Argon2id hash using a
// constant-time comparison.
func VerifyPassword(hash, pw string) (bool, error) {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, ErrInvalidHash
	}

	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil {
		return false, ErrInvalidHash
	}

	var p Argon2Params
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.MemoryKiB, &p.Iterations, &p.Parallelism); err != nil {
		return false, ErrInvalidHash
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, ErrInvalidHash
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, ErrInvalidHash
	}

	got := argon2.IDKey([]byte(pw), salt, p.Iterations, p.MemoryKiB, p.Parallelism, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// GenerateDEK returns 32 random bytes for use as a per-tenant data-encryption key.
func GenerateDEK() ([]byte, error) {
	dek := make([]byte, keyLen)
	if _, err := rand.Read(dek); err != nil {
		return nil, fmt.Errorf("generating dek: %w", err)
	}
	return dek, nil
}

// WrapDEK encrypts dek under kek with AES-256-GCM, returning base64(nonce‖ct).
func WrapDEK(kek, dek []byte) (string, error) {
	gcm, err := newGCM(kek)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("generating nonce: %w", err)
	}
	sealed := gcm.Seal(nonce, nonce, dek, nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// UnwrapDEK reverses WrapDEK, returning the plaintext DEK.
func UnwrapDEK(kek []byte, wrapped string) ([]byte, error) {
	gcm, err := newGCM(kek)
	if err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(wrapped)
	if err != nil {
		return nil, fmt.Errorf("decoding wrapped dek: %w", err)
	}
	ns := gcm.NonceSize()
	if len(raw) < ns {
		return nil, errors.New("wrapped dek too short")
	}
	nonce, ct := raw[:ns], raw[ns:]
	dek, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, fmt.Errorf("unwrapping dek: %w", err)
	}
	return dek, nil
}

// EncryptFile encrypts src into dst using chunked AES-256-GCM under dek.
func EncryptFile(dek []byte, src, dst string) error {
	gcm, err := newGCM(dek)
	if err != nil {
		return err
	}

	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("opening plaintext: %w", err)
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("creating ciphertext: %w", err)
	}
	defer out.Close()

	header := make([]byte, 0, len(fileMagic)+1+4)
	header = append(header, fileMagic...)
	header = append(header, fileVersion)
	header = binary.BigEndian.AppendUint32(header, chunkSize)
	if _, err := out.Write(header); err != nil {
		return fmt.Errorf("writing header: %w", err)
	}

	buf := make([]byte, chunkSize)
	for {
		n, readErr := io.ReadFull(in, buf)
		if n > 0 {
			if err := writeChunk(out, gcm, buf[:n]); err != nil {
				return err
			}
		}
		if readErr == io.EOF || readErr == io.ErrUnexpectedEOF {
			break
		}
		if readErr != nil {
			return fmt.Errorf("reading plaintext: %w", readErr)
		}
	}

	if err := out.Sync(); err != nil {
		return fmt.Errorf("syncing ciphertext: %w", err)
	}
	return out.Close()
}

// DecryptFile reverses EncryptFile, verifying each chunk's GCM tag.
func DecryptFile(dek []byte, src, dst string) error {
	gcm, err := newGCM(dek)
	if err != nil {
		return err
	}

	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("opening ciphertext: %w", err)
	}
	defer in.Close()

	header := make([]byte, len(fileMagic)+1+4)
	if _, err := io.ReadFull(in, header); err != nil {
		return ErrBadFileFormat
	}
	if string(header[:4]) != fileMagic || header[4] != fileVersion {
		return ErrBadFileFormat
	}

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("creating plaintext: %w", err)
	}
	defer out.Close()

	nonce := make([]byte, gcm.NonceSize())
	lenBuf := make([]byte, 4)
	for {
		if _, err := io.ReadFull(in, nonce); err != nil {
			if err == io.EOF {
				break
			}
			return fmt.Errorf("reading nonce: %w", err)
		}
		if _, err := io.ReadFull(in, lenBuf); err != nil {
			return fmt.Errorf("reading chunk length: %w", err)
		}
		ct := make([]byte, binary.BigEndian.Uint32(lenBuf))
		if _, err := io.ReadFull(in, ct); err != nil {
			return fmt.Errorf("reading chunk: %w", err)
		}
		plain, err := gcm.Open(nil, nonce, ct, nil)
		if err != nil {
			return fmt.Errorf("decrypting chunk: %w", err)
		}
		if _, err := out.Write(plain); err != nil {
			return fmt.Errorf("writing plaintext: %w", err)
		}
	}

	if err := out.Sync(); err != nil {
		return fmt.Errorf("syncing plaintext: %w", err)
	}
	return out.Close()
}

func writeChunk(out io.Writer, gcm cipher.AEAD, plain []byte) error {
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return fmt.Errorf("generating nonce: %w", err)
	}
	ct := gcm.Seal(nil, nonce, plain, nil)
	if _, err := out.Write(nonce); err != nil {
		return fmt.Errorf("writing nonce: %w", err)
	}
	lenBuf := binary.BigEndian.AppendUint32(nil, uint32(len(ct)))
	if _, err := out.Write(lenBuf); err != nil {
		return fmt.Errorf("writing chunk length: %w", err)
	}
	if _, err := out.Write(ct); err != nil {
		return fmt.Errorf("writing chunk: %w", err)
	}
	return nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != keyLen {
		return nil, fmt.Errorf("key must be %d bytes, got %d", keyLen, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("creating cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("creating gcm: %w", err)
	}
	if gcm.NonceSize() != gcmNonceSize {
		return nil, fmt.Errorf("unexpected gcm nonce size %d", gcm.NonceSize())
	}
	return gcm, nil
}
