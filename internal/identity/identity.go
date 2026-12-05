// Package identity gives each device an identity that lives on its /perm
// partition rather than in its OS image, so one image can serve a fleet.
//
// On first boot a device generates an ML-DSA-87 key (to sign what it
// reports) and a post-quantum hybrid age key (to decrypt releases). They
// replaced Ed25519 and X25519 keys, 256-bit curves the NSA's December 2026
// advisory leaves off its approved list: a device with those (in files of
// other names) makes new keys, and must be claimed again. When the workstation claims it, it
// signs a Record with the project key binding the device's name to those
// public keys and to the board's hardware serial. The device checks that
// record at every start, so an edited record, or one copied from another
// device, is refused. The private keys never leave the device.
package identity

import (
	"bytes"
	"crypto/mldsa"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"filippo.io/age"
	"github.com/sigstore/sigstore/pkg/signature"

	"github.com/ascension-association/ramekin/internal/manifest"
)

// Record is what the workstation signs when it claims a device.
type Record struct {
	Name         string    `json:"name"`
	PublicKey    string    `json:"public_key"` // ML-DSA-87, base64
	AgeRecipient string    `json:"age_recipient"`
	HardwareID   string    `json:"hardware_id"`
	ClaimedAt    time.Time `json:"claimed_at"`
}

// SignatureHeader carries a device's ML-DSA-87 signature over a response
// or report body, as base64.
const SignatureHeader = "Ramekin-Signature"

// Files in the identity directory (on /perm, readable only by root).
const (
	keyFile    = "device-mldsa.key" // ML-DSA-87 seed, hex
	ageFile    = "age-pq.key"       // AGE-SECRET-KEY-PQ-1...
	fleetFile  = "fleet-pq.key"     // the project's shared age key, if it gave one
	recordFile = "record.json"      // manifest.Envelope of a Record
	tokenFile  = "api-token"
)

func keyParams() mldsa.Parameters { return mldsa.MLDSA87() }

// signOpts separates device signatures from any other use of the keys.
var signOpts = &mldsa.Options{Context: "ramekin device v1"}

// Identity is a device's keys and, once claimed, its signed record.
type Identity struct {
	Dir    string
	Key    *mldsa.PrivateKey
	Age    *age.HybridIdentity
	Record *Record // nil until claimed
	Token  string  // API token, set when claimed
	// Fleet is the project's shared age key, given at claim time so the
	// device can install releases published before it was claimed.
	Fleet *age.HybridIdentity
}

// Ensure loads the device's keys from dir, generating any that are missing.
func Ensure(dir string) (*Identity, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	id := &Identity{Dir: dir}
	seed, err := readOrCreate(filepath.Join(dir, keyFile), func() string {
		s := make([]byte, mldsa.PrivateKeySize)
		rand.Read(s)
		return hex.EncodeToString(s)
	})
	if err != nil {
		return nil, err
	}
	b, err := hex.DecodeString(seed)
	if err != nil || len(b) != mldsa.PrivateKeySize {
		return nil, fmt.Errorf("%s is corrupt", keyFile)
	}
	if id.Key, err = mldsa.NewPrivateKey(keyParams(), b); err != nil {
		return nil, fmt.Errorf("%s: %w", keyFile, err)
	}
	ak, err := readOrCreate(filepath.Join(dir, ageFile), func() string {
		k, _ := age.GenerateHybridIdentity()
		return k.String()
	})
	if err != nil {
		return nil, err
	}
	if id.Age, err = age.ParseHybridIdentity(ak); err != nil {
		return nil, fmt.Errorf("%s: %w", ageFile, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, fleetFile)); err == nil {
		if id.Fleet, err = age.ParseHybridIdentity(strings.TrimSpace(string(b))); err != nil {
			return nil, fmt.Errorf("%s: %w", fleetFile, err)
		}
	}
	return id, nil
}

// SaveFleetKey decrypts the project's fleet key, which the claim sent
// encrypted to this device's age key, and keeps it.
func (id *Identity) SaveFleetKey(encrypted []byte) error {
	r, err := age.Decrypt(bytes.NewReader(encrypted), id.Age)
	if err != nil {
		return fmt.Errorf("fleet key: %w", err)
	}
	b, err := io.ReadAll(io.LimitReader(r, 1<<10))
	if err != nil {
		return err
	}
	k, err := age.ParseHybridIdentity(strings.TrimSpace(string(b)))
	if err != nil {
		return fmt.Errorf("fleet key: %w", err)
	}
	if err := writeFile(filepath.Join(id.Dir, fleetFile), []byte(k.String()+"\n")); err != nil {
		return err
	}
	id.Fleet = k
	return nil
}

func readOrCreate(path string, gen func() string) (string, error) {
	b, err := os.ReadFile(path)
	if err == nil {
		return strings.TrimSpace(string(b)), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	v := gen()
	return v, writeFile(path, []byte(v+"\n"))
}

// PublicKey is the device's ML-DSA-87 public key, base64.
func (id *Identity) PublicKey() string {
	return base64.StdEncoding.EncodeToString(id.Key.PublicKey().Bytes())
}

// Sign signs b with the device key.
func (id *Identity) Sign(b []byte) string {
	sig, err := id.Key.Sign(rand.Reader, b, signOpts)
	if err != nil {
		return "" // can't happen: Sign fails only on a bad context
	}
	return base64.StdEncoding.EncodeToString(sig)
}

// Load reads the signed record, if any, and checks it against the project
// key, this device's keys and its hardware. A missing record means the
// device is unclaimed (nil error, nil Record); any other problem is an error,
// and the device should be treated as unclaimed until it is claimed again.
func (id *Identity) Load(v signature.Verifier, hardwareID string) error {
	b, err := os.ReadFile(filepath.Join(id.Dir, recordFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	rec, err := id.check(b, v, hardwareID)
	if err != nil {
		return err
	}
	tok, err := os.ReadFile(filepath.Join(id.Dir, tokenFile))
	if err != nil {
		return fmt.Errorf("identity has no API token: %w", err)
	}
	id.Record, id.Token = rec, strings.TrimSpace(string(tok))
	return nil
}

func (id *Identity) check(envelope []byte, v signature.Verifier, hardwareID string) (*Record, error) {
	if v == nil {
		return nil, errors.New("the device has no project key to check its identity record with")
	}
	var rec Record
	if err := manifest.OpenInto(envelope, v, &rec); err != nil {
		return nil, fmt.Errorf("identity record %w", err)
	}
	switch {
	case rec.Name == "":
		return nil, errors.New("identity record has no name")
	case rec.PublicKey != id.PublicKey():
		return nil, errors.New("identity record is for another device's key")
	case rec.AgeRecipient != id.Age.Recipient().String():
		return nil, errors.New("identity record is for another device's age key")
	case rec.HardwareID != hardwareID:
		return nil, fmt.Errorf("identity record is for hardware %q, but this is %q", rec.HardwareID, hardwareID)
	}
	return &rec, nil
}

// Claim checks a record signed by the workstation and stores it with the
// API token, completing the claim.
func (id *Identity) Claim(envelope []byte, token string, v signature.Verifier, hardwareID string) error {
	rec, err := id.check(envelope, v, hardwareID)
	if err != nil {
		return err
	}
	if len(token) < 16 {
		return errors.New("API token is too short")
	}
	if err := writeFile(filepath.Join(id.Dir, tokenFile), []byte(token+"\n")); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(id.Dir, recordFile), envelope); err != nil {
		return err
	}
	id.Record, id.Token = rec, token
	return nil
}

// Verify checks a device's signature (from SignatureHeader) over b.
func Verify(publicKey string, b []byte, sig string) error {
	raw, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil {
		return errors.New("invalid device public key")
	}
	pub, err := mldsa.NewPublicKey(keyParams(), raw)
	if err != nil {
		return errors.New("invalid device public key (devices from older ramekin releases must be claimed again)")
	}
	s, err := base64.StdEncoding.DecodeString(sig)
	if err != nil || mldsa.Verify(pub, b, s, signOpts) != nil {
		return errors.New("signature does not match the device's key")
	}
	return nil
}

// writeFile replaces path atomically, readable only by its owner.
func writeFile(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	d, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
