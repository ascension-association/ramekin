// Package redact replaces what identifies a household in text a device
// produced (logs, status, process lists) with stable pseudonyms, so the
// text can be shared to get help: IP addresses, MAC addresses and site
// names. The same value gets the same pseudonym throughout one Redactor, so
// patterns ("the same device keeps reconnecting") survive, but a new
// Redactor's random key gives different ones, so pseudonyms can't be
// matched across bundles or reversed by trying likely values.
//
// Free text such as a name someone gave a device ("Sam's phone") isn't
// recognized: read the result before sharing it.
package redact

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"regexp"
	"strings"
	"sync"
)

// Redactor replaces identifying values with pseudonyms.
type Redactor struct {
	key         []byte
	secretsOnly bool // see Secrets

	mu   sync.Mutex
	seen map[string]string
}

// New returns a Redactor with a fresh random key.
func New() *Redactor {
	key := make([]byte, 32)
	rand.Read(key)
	return &Redactor{key: key, seen: map[string]string{}}
}

var (
	macRE = regexp.MustCompile(`(?i)\b[0-9a-f]{2}(?::[0-9a-f]{2}){5}\b`)
	// Candidate IPv6 (validated by netip) and IPv4 addresses, with an
	// optional /prefix.
	ipv6RE = regexp.MustCompile(`(?i)\b(?:[0-9a-f]{0,4}:){2,7}[0-9a-f]{0,4}(?:%\w+)?\b`)
	ipv4RE = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	// Host names: two or more labels ending in a letter-only top label.
	hostRE = regexp.MustCompile(`(?i)\b(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,24}\b`)
)

// fileExts end names that are files, not sites ("state.json").
var fileExts = map[string]bool{
	"go": true, "json": true, "yaml": true, "yml": true, "sif": true, "txt": true, "age": true,
	"log": true, "conf": true, "sh": true, "md": true, "def": true, "img": true, "pem": true,
	"key": true, "pub": true, "so": true, "service": true, "toml": true, "csv": true, "pcap": true,
	"tmp": true, "bak": true, "html": true, "js": true, "css": true, "py": true, "local": false,
}

// keepHosts are infrastructure, not a household's browsing: kept, with
// their subdomains, as they help explain update and time problems.
var keepHosts = []string{"github.com", "githubusercontent.com", "ntp.org", "cgr.dev", "gokrazy.org"}

// String returns s with identifying values replaced.
func (r *Redactor) String(s string) string {
	if r.secretsOnly {
		return s
	}
	s = macRE.ReplaceAllStringFunc(s, func(m string) string { return r.pseudonym("mac", strings.ToLower(m)) })
	s = ipv6RE.ReplaceAllStringFunc(s, func(m string) string {
		a, err := netip.ParseAddr(strings.SplitN(m, "%", 2)[0])
		if err != nil || !a.Is6() || keepAddr(a) {
			return m
		}
		return r.pseudonym("ip6", a.String())
	})
	s = ipv4RE.ReplaceAllStringFunc(s, func(m string) string {
		a, err := netip.ParseAddr(m)
		if err != nil || keepAddr(a) {
			return m
		}
		return r.pseudonym("ip4", a.String())
	})
	s = hostRE.ReplaceAllStringFunc(s, func(m string) string {
		lower := strings.ToLower(m)
		if fileExts[lower[strings.LastIndexByte(lower, '.')+1:]] {
			return m
		}
		for _, k := range keepHosts {
			if lower == k || strings.HasSuffix(lower, "."+k) {
				return m
			}
		}
		return r.pseudonym("site", lower)
	})
	return s
}

// keepAddr reports addresses that identify no one: loopback, unspecified,
// and the like.
func keepAddr(a netip.Addr) bool {
	return a.IsLoopback() || a.IsUnspecified() || a.IsMulticast() || a.IsLinkLocalMulticast()
}

// pseudonym is kind-<6 hex digits>, the same for the same value.
func (r *Redactor) pseudonym(kind, v string) string {
	k := kind + " " + v
	r.mu.Lock()
	defer r.mu.Unlock()
	if p, ok := r.seen[k]; ok {
		return p
	}
	m := hmac.New(sha256.New, r.key)
	m.Write([]byte(k))
	p := kind + "-" + hex.EncodeToString(m.Sum(nil)[:3])
	r.seen[k] = p
	return p
}

// Secrets returns a Redactor that only hides secrets (in JSON): for a
// bundle someone chose not to redact.
func Secrets() *Redactor { return &Redactor{secretsOnly: true} }

// secretKey reports setting names whose values are secrets.
func secretKey(name string) bool {
	n := strings.ToUpper(name)
	for _, s := range []string{"KEY", "TOKEN", "SECRET", "PASS", "AUTH", "CREDENTIAL", "IDENTITY"} {
		if strings.Contains(n, s) {
			return true
		}
	}
	return false
}

// JSON redacts a decoded JSON value: secret-looking keys' values are hidden
// whatever they hold, and every other string is redacted with String.
func (r *Redactor) JSON(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			if s, ok := x.(string); ok && secretKey(k) && s != "" {
				out[k] = "<hidden>"
				continue
			}
			out[r.String(k)] = r.JSON(x)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = r.JSON(x)
		}
		return out
	case string:
		// KEY=value pairs (container env) with a secret-looking key.
		if k, _, ok := strings.Cut(v, "="); ok && secretKey(k) && !strings.ContainsAny(k, " \t") {
			return k + "=<hidden>"
		}
		return r.String(v)
	default:
		return v
	}
}
