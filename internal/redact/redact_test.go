package redact

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestString(t *testing.T) {
	r := New()
	in := "2026/12/14 dns: blocked casino.example.com for 192.168.1.20 (mac AA:BB:CC:DD:EE:01) via 2001:db8::5; " +
		"again casino.example.com for 192.168.1.20; listening on 127.0.0.1:8095 and [::]:53; " +
		"loaded state.json and fltr.sif; fetched https://github.com/x/y/releases; version 0.3.10 (go1.27.5)"
	out := r.String(in)
	for _, gone := range []string{"casino.example.com", "192.168.1.20", "AA:BB:CC:DD:EE:01", "2001:db8::5"} {
		if strings.Contains(out, gone) {
			t.Errorf("%q still in %q", gone, out)
		}
	}
	for _, kept := range []string{"127.0.0.1:8095", "[::]:53", "state.json", "fltr.sif", "github.com", "0.3.10", "go1.27.5"} {
		if !strings.Contains(out, kept) {
			t.Errorf("%q lost from %q", kept, out)
		}
	}
	// The same value, the same pseudonym.
	site := r.String("casino.example.com")
	if strings.Count(out, site) != 2 || !strings.HasPrefix(site, "site-") {
		t.Errorf("pseudonym %q not reused in %q", site, out)
	}
	if ip := r.String("192.168.1.20"); strings.Count(out, ip) != 2 || !strings.HasPrefix(ip, "ip4-") {
		t.Errorf("pseudonym %q not reused", ip)
	}
	// Another bundle, other pseudonyms.
	if New().String("casino.example.com") == site {
		t.Error("two Redactors gave the same pseudonym")
	}
}

func TestJSON(t *testing.T) {
	var v any
	json.Unmarshal([]byte(`{"api_token":"abc","container":{"env":{"FLTR_ARGS":"-targets=192.168.1.50","API_KEY":"s3cret"},"command":["fltr","DB_PASSWORD=hunter2"]},"version":"1.2.3"}`), &v)
	var sb strings.Builder
	enc := json.NewEncoder(&sb)
	enc.SetEscapeHTML(false) // as the bundle is written
	enc.Encode(New().JSON(v))
	out := sb.String()
	for _, gone := range []string{"abc", "s3cret", "hunter2", "192.168.1.50"} {
		if strings.Contains(out, gone) {
			t.Errorf("%q still in %s", gone, out)
		}
	}
	for _, kept := range []string{`"api_token":"<hidden>"`, "DB_PASSWORD=<hidden>", "-targets=ip4-", `"version":"1.2.3"`} {
		if !strings.Contains(out, kept) {
			t.Errorf("%s missing from %s", kept, out)
		}
	}
}
