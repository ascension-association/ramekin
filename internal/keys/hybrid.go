package keys

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"

	"github.com/sigstore/sigstore/pkg/cryptoutils"
	"github.com/sigstore/sigstore/pkg/signature"
)

// Signing keys are hybrid: ECDSA P-384 and ML-DSA-87 (FIPS 204), and both
// sign everything (package manifest's envelopes carry both signatures), so
// a signature holds as long as either algorithm does. The NSA's December
// 2026 advisory leaves 256-bit elliptic curves (P-256, Ed25519, X25519) off
// its approved list; P-384 is the curve it keeps, and ML-DSA-87 is what its
// CNSA 2.0 suite requires.
//
// Both halves live in the same PEM file, the ECDSA block first. SIF images
// carry the ECDSA half's signature, over SHA-384 (the hash CNSA pairs with
// P-384); check them with `ramekin verify`: `apptainer verify --key`
// assumes SHA-256 and rejects them.

const (
	pqPrivateType = "ML-DSA-87 PRIVATE KEY" // the 32-byte seed
	pqPublicType  = "ML-DSA-87 PUBLIC KEY"
)

func pqParams() mldsa.Parameters { return mldsa.MLDSA87() }

// pqOpts separates these signatures from any other use of the keys.
var pqOpts = &mldsa.Options{Context: "ramekin envelope v1"}

// HybridSigner signs with both halves of a project key: it is the ECDSA
// signature.Signer (used as is for SIF images), plus PQ.
type HybridSigner struct {
	signature.Signer
	PQ *mldsa.PrivateKey
}

// SignPQ returns the ML-DSA signature over payload.
func (h *HybridSigner) SignPQ(payload []byte) ([]byte, error) {
	return h.PQ.Sign(rand.Reader, payload, pqOpts)
}

// HybridVerifier checks both halves: it is the ECDSA signature.Verifier,
// plus PQ.
type HybridVerifier struct {
	signature.Verifier
	PQ *mldsa.PublicKey
}

// VerifyPQ checks the ML-DSA signature over payload.
func (h *HybridVerifier) VerifyPQ(sig, payload []byte) error {
	if len(sig) == 0 {
		return errors.New("no ML-DSA signature")
	}
	if err := mldsa.Verify(h.PQ, payload, sig, pqOpts); err != nil {
		return fmt.Errorf("ML-DSA signature: %w", err)
	}
	return nil
}

// generateHybrid returns the PEM files of a new hybrid keypair.
func generateHybrid() (privPEM, pubPEM []byte, err error) {
	ec, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	pq, err := mldsa.GenerateKey(pqParams())
	if err != nil {
		return nil, nil, err
	}
	ecPriv, err := cryptoutils.MarshalPrivateKeyToPEM(ec)
	if err != nil {
		return nil, nil, err
	}
	ecPub, err := cryptoutils.MarshalPublicKeyToPEM(ec.Public())
	if err != nil {
		return nil, nil, err
	}
	privPEM = append(ecPriv, pem.EncodeToMemory(&pem.Block{Type: pqPrivateType, Bytes: pq.Bytes()})...)
	pubPEM = append(ecPub, pem.EncodeToMemory(&pem.Block{Type: pqPublicType, Bytes: pq.PublicKey().Bytes()})...)
	return privPEM, pubPEM, nil
}

// pemBlock returns the bytes of the first block of type typ in b.
func pemBlock(b []byte, typ string) []byte {
	for {
		var blk *pem.Block
		blk, b = pem.Decode(b)
		if blk == nil {
			return nil
		}
		if blk.Type == typ {
			return blk.Bytes
		}
	}
}

// errOldKey is for keys from before hybrid keys.
var errOldKey = errors.New("this key is from an older ramekin (ECDSA P-256 alone): make new keys with `ramekin keys generate`, and claim the devices again")

// parseHybridSigner parses a hybrid private key file.
func parseHybridSigner(b []byte) (*HybridSigner, error) {
	priv, err := cryptoutils.UnmarshalPEMToPrivateKey(b, cryptoutils.SkipPassword)
	if err != nil {
		return nil, err
	}
	ec, ok := priv.(*ecdsa.PrivateKey)
	if !ok || ec.Curve != elliptic.P384() {
		return nil, errOldKey
	}
	seed := pemBlock(b, pqPrivateType)
	if seed == nil {
		return nil, errOldKey
	}
	pq, err := mldsa.NewPrivateKey(pqParams(), seed)
	if err != nil {
		return nil, fmt.Errorf("ML-DSA key: %w", err)
	}
	s, err := signature.LoadSigner(ec, crypto.SHA384)
	if err != nil {
		return nil, err
	}
	return &HybridSigner{Signer: s, PQ: pq}, nil
}

// parseHybridVerifier parses a hybrid public key file.
func parseHybridVerifier(b []byte) (*HybridVerifier, error) {
	pub, err := cryptoutils.UnmarshalPEMToPublicKey(b)
	if err != nil {
		return nil, err
	}
	ec, ok := pub.(*ecdsa.PublicKey)
	if !ok || ec.Curve != elliptic.P384() {
		return nil, errOldKey
	}
	raw := pemBlock(b, pqPublicType)
	if raw == nil {
		return nil, errOldKey
	}
	pq, err := mldsa.NewPublicKey(pqParams(), raw)
	if err != nil {
		return nil, fmt.Errorf("ML-DSA key: %w", err)
	}
	v, err := signature.LoadVerifier(ec, crypto.SHA384)
	if err != nil {
		return nil, err
	}
	return &HybridVerifier{Verifier: v, PQ: pq}, nil
}

// NewHybrid makes a hybrid keypair in memory, returning its signer,
// verifier and public key file (for tests and tools).
func NewHybrid() (*HybridSigner, *HybridVerifier, []byte, error) {
	privPEM, pubPEM, err := generateHybrid()
	if err != nil {
		return nil, nil, nil, err
	}
	s, err := parseHybridSigner(privPEM)
	if err != nil {
		return nil, nil, nil, err
	}
	v, err := parseHybridVerifier(pubPEM)
	if err != nil {
		return nil, nil, nil, err
	}
	return s, v, pubPEM, nil
}
