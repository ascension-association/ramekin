package keys

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
	"github.com/sigstore/sigstore/pkg/cryptoutils"
)

func TestGenerateAndLoad(t *testing.T) {
	dir := t.TempDir()
	priv, pub := filepath.Join(dir, "sign.key"), filepath.Join(dir, "sign.pub")
	if err := GenerateSigning(priv, pub); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSigner(priv)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.(*HybridSigner); !ok {
		t.Fatalf("LoadSigner = %T", s)
	}
	b, _ := os.ReadFile(pub)
	v, err := LoadVerifier(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := v.(*HybridVerifier); !ok {
		t.Fatalf("LoadVerifier = %T", v)
	}
	// The first block is the ECDSA P-384 key, for apptainer.
	k, err := cryptoutils.UnmarshalPEMToPublicKey(b)
	if err != nil || k.(*ecdsa.PublicKey).Curve != elliptic.P384() {
		t.Errorf("first block: %v", err)
	}
}

// Keys from before (ECDSA P-256 alone) are refused, saying what to do.
func TestOldKeysRefused(t *testing.T) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	privPEM, _ := cryptoutils.MarshalPrivateKeyToPEM(k)
	pubPEM, _ := cryptoutils.MarshalPublicKeyToPEM(k.Public())
	path := filepath.Join(t.TempDir(), "old.key")
	os.WriteFile(path, privPEM, 0o600)
	if _, err := LoadSigner(path); !errors.Is(err, errOldKey) {
		t.Errorf("old private key: %v", err)
	}
	if _, err := LoadVerifier(pubPEM); !errors.Is(err, errOldKey) {
		t.Errorf("old public key: %v", err)
	}
	// A P-384 key without its ML-DSA half too.
	k384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	pub384, _ := cryptoutils.MarshalPublicKeyToPEM(k384.Public())
	if _, err := LoadVerifier(pub384); !errors.Is(err, errOldKey) {
		t.Errorf("P-384 alone: %v", err)
	}
}

func TestAgeKeysArePostQuantum(t *testing.T) {
	dir := t.TempDir()
	rcpt, err := GenerateAge(filepath.Join(dir, "fleet.agekey"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rcpt, "age1pq1") {
		t.Errorf("recipient %q isn't a hybrid one", rcpt)
	}
	if _, err := ParseRecipients([]string{rcpt}, ""); err != nil {
		t.Errorf("parsing it back: %v", err)
	}
	old, _ := age.GenerateX25519Identity()
	if _, err := ParseRecipients([]string{old.Recipient().String()}, ""); err == nil {
		t.Error("accepted an X25519 recipient")
	}
	id, err := ReadAgeIdentity(filepath.Join(dir, "fleet.agekey"))
	if err != nil || !strings.HasPrefix(id, "AGE-SECRET-KEY-PQ-") {
		t.Errorf("ReadAgeIdentity = %.20q, %v", id, err)
	}
}
