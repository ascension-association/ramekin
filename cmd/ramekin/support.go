package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/ascension-association/ramekin/internal/redact"
)

// supportReadme opens a support bundle, so whoever receives it knows what
// it holds and what was hidden.
const supportReadme = `Ramekin support bundle for device %s, collected %s with ramekin %s.

status.json     what the device runs: releases, app status, firmware, resources
settings.json   the device's settings (secrets always hidden)
processes.json  the processes running on the device
logs.txt        the app's and the agent's recent logs
errors.txt      anything that couldn't be collected (if present)

%s
`

const supportRedacted = `Redacted: IP addresses, MAC addresses and site names are replaced with
pseudonyms (ip4-…, ip6-…, mac-…, site-…). The same value has the same
pseudonym throughout this bundle, but not in another bundle. Names people
typed, such as a device's name, aren't recognized: read the files before
sharing them.`

const supportUnredacted = `NOT redacted (--no-redact): addresses and site names are as the device
logged them. Only settings' secrets are hidden.`

// cmdSupport collects what helps someone else diagnose a device into one
// file, redacted by default.
func cmdSupport(ctx context.Context, args []string) error {
	fl := flags("support")
	out := fl.String("o", "", "file to write (default ramekin-support-<device>-<time>.tar.gz)")
	noRedact := fl.Bool("no-redact", false, "keep IP addresses, MAC addresses and site names as they are")
	pos, err := parse(fl, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("usage: ramekin support <device> [-o file] [--no-redact]")
	}
	p, err := loadProject()
	if err != nil {
		return err
	}
	dev, err := resolveDevice(p, pos[0])
	if err != nil {
		return err
	}
	d := &dev
	now := time.Now()
	if *out == "" {
		*out = fmt.Sprintf("ramekin-support-%s-%s.tar.gz", safeName(pos[0]), now.Format("20060102-150405"))
	}

	r := redact.New()
	note := supportRedacted
	if *noRedact {
		r, note = nil, supportUnredacted
	}
	files := map[string][]byte{}
	var failed []string
	get := func(name, path string) {
		b, err := deviceGet(ctx, d, path)
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s (%s): %v", name, path, err))
			return
		}
		files[name] = redactBody(r, name, b)
	}
	if _, b, err := d.status(ctx, time.Minute); err != nil {
		failed = append(failed, fmt.Sprintf("status.json: %v", err))
	} else {
		files["status.json"] = redactBody(r, "status.json", b)
	}
	get("settings.json", "/v1/settings")
	get("processes.json", "/v1/processes")
	get("logs.txt", "/v1/logs")
	if len(failed) > 0 {
		files["errors.txt"] = []byte(strings.Join(failed, "\n") + "\n")
	}
	files["README.txt"] = []byte(fmt.Sprintf(supportReadme, pos[0], now.Format(time.RFC3339), currentVersion(), note))

	if err := writeBundle(*out, files, now); err != nil {
		return err
	}
	fmt.Printf("wrote %s (%d files", *out, len(files))
	if len(failed) > 0 {
		fmt.Printf("; %d couldn't be collected, see errors.txt", len(failed))
	}
	fmt.Println(")")
	if r != nil {
		fmt.Println("Addresses and site names are pseudonyms. Names people typed aren't recognized: read it before sharing.")
	}
	return nil
}

// deviceGet returns the body of a GET on the device's API.
func deviceGet(ctx context.Context, d *deviceRecord, path string) ([]byte, error) {
	resp, err := d.do(ctx, http.MethodGet, path, nil, time.Minute)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode > 299 {
		return nil, fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	return b, nil
}

// redactBody redacts a collected file: JSON as values (hiding secrets),
// anything else as text. r nil keeps it as it is, but still hides secrets
// in settings.
func redactBody(r *redact.Redactor, name string, b []byte) []byte {
	if !strings.HasSuffix(name, ".json") {
		if r == nil {
			return b
		}
		return []byte(r.String(string(b)))
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		if r == nil {
			return b
		}
		return []byte(r.String(string(b)))
	}
	if r == nil {
		r = redact.Secrets()
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	enc.Encode(r.JSON(v))
	return buf.Bytes()
}

// writeBundle writes files to a gzipped tar at path.
func writeBundle(path string, files map[string][]byte, now time.Time) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(f)
	tw := tar.NewWriter(zw)
	for _, name := range []string{"README.txt", "status.json", "settings.json", "processes.json", "logs.txt", "errors.txt"} {
		b, ok := files[name]
		if !ok {
			continue
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(b)), ModTime: now}); err != nil {
			f.Close()
			return err
		}
		if _, err := tw.Write(b); err != nil {
			f.Close()
			return err
		}
	}
	if err := tw.Close(); err != nil {
		f.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// safeName keeps a device name usable in a file name.
func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ' ' || r == ':' {
			return '_'
		}
		return r
	}, s)
}
