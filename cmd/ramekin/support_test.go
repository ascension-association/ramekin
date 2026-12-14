package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readBundle returns a support bundle's files.
func readBundle(t *testing.T, path string) map[string]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(zr)
	files := map[string]string{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return files
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(tr)
		files[h.Name] = string(b)
	}
}

func TestSupportBundle(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/status":
			io.WriteString(w, `{"app":{"running":true},"ip":"192.168.1.40"}`)
		case "/v1/settings":
			io.WriteString(w, `{"api_token":"tok","container":{"env":{"FLTR_ARGS":"-targets=192.168.1.50","API_KEY":"k"}}}`)
		case "/v1/logs":
			io.WriteString(w, "dns: blocked casino.example.com for 192.168.1.50 (aa:bb:cc:dd:ee:01)\n")
		default:
			http.NotFound(w, r) // processes: an older agent
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ramekin.yaml"), []byte("name: app\n"), 0o600)
	t.Chdir(dir)

	out := filepath.Join(dir, "bundle.tar.gz")
	if err := cmdSupport(context.Background(), []string{srv.URL, "-o", out}); err != nil {
		t.Fatal(err)
	}
	files := readBundle(t, out)
	all := strings.Join([]string{files["status.json"], files["settings.json"], files["logs.txt"]}, "\n")
	for _, gone := range []string{"192.168.1.40", "192.168.1.50", "casino.example.com", "aa:bb:cc:dd:ee:01", `"tok"`, `"k"`} {
		if strings.Contains(all, gone) {
			t.Errorf("%s is in the bundle", gone)
		}
	}
	// The same device, the same pseudonym, in settings and logs.
	ip := strings.Fields(strings.SplitN(files["logs.txt"], " for ", 2)[1])[0]
	if !strings.HasPrefix(ip, "ip4-") || !strings.Contains(files["settings.json"], "-targets="+ip) {
		t.Errorf("pseudonym %q not the same across files:\n%s\n%s", ip, files["logs.txt"], files["settings.json"])
	}
	if !strings.Contains(files["errors.txt"], "processes.json") || !strings.Contains(files["README.txt"], "Redacted") {
		t.Errorf("errors.txt = %q, README = %q", files["errors.txt"], files["README.txt"])
	}

	// --no-redact keeps addresses, but still hides secrets; and won't
	// overwrite a bundle.
	if err := cmdSupport(context.Background(), []string{srv.URL, "-o", out}); err == nil {
		t.Error("overwrote an existing bundle")
	}
	raw := filepath.Join(dir, "raw.tar.gz")
	if err := cmdSupport(context.Background(), []string{srv.URL, "-o", raw, "--no-redact"}); err != nil {
		t.Fatal(err)
	}
	files = readBundle(t, raw)
	if !strings.Contains(files["logs.txt"], "192.168.1.50") || strings.Contains(files["settings.json"], `"tok"`) ||
		!strings.Contains(files["README.txt"], "NOT redacted") {
		t.Errorf("unredacted bundle: %v", files)
	}
}
