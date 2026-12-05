package manifest

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ascension-association/ramekin/internal/keys"
)

// With hybrid keys, an envelope needs both signatures, each over the
// payload.
func TestHybridEnvelope(t *testing.T) {
	s, v, _, err := keys.NewHybrid()
	if err != nil {
		t.Fatal(err)
	}
	env, err := Sign(&Manifest{Name: "app", Version: "1.0.0", Serial: 7}, s)
	if err != nil {
		t.Fatal(err)
	}
	m, err := Open(env, v)
	if err != nil || m.Serial != 7 {
		t.Fatalf("Open = %+v, %v", m, err)
	}

	var e Envelope
	json.Unmarshal(env, &e)
	if len(e.SignatureMLDSA) == 0 {
		t.Fatal("no ML-DSA signature")
	}
	mutate := func(f func(*Envelope)) []byte {
		c := e
		f(&c)
		b, _ := json.Marshal(c)
		return b
	}
	// ECDSA alone isn't enough.
	if _, err := Open(mutate(func(c *Envelope) { c.SignatureMLDSA = nil }), v); err == nil || !strings.Contains(err.Error(), "ML-DSA") {
		t.Errorf("without the ML-DSA signature: %v", err)
	}
	// Nor ML-DSA alone.
	if _, err := Open(mutate(func(c *Envelope) { c.Signature = nil }), v); err == nil {
		t.Error("opened without the ECDSA signature")
	}
	// A payload that only one key signed fails.
	forged := mutate(func(c *Envelope) {
		c.Payload = bytes.Replace(c.Payload, []byte(`"serial":7`), []byte(`"serial":8`), 1)
		c.Signature, _ = s.SignMessage(bytes.NewReader(c.Payload)) // as if ECDSA were broken
	})
	if _, err := Open(forged, v); err == nil {
		t.Error("opened a payload the ML-DSA key never signed")
	}
	// Another project's keys fail.
	_, other, _, _ := keys.NewHybrid()
	if _, err := Open(env, other); err == nil {
		t.Error("opened with another project's keys")
	}
}
