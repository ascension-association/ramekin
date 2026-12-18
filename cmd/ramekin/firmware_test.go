package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// A fleet made from a device whose API listens only on loopback keeps it
// there: on a server with a public address, the default (:8095) would put
// the plain-HTTP API on the internet.
func TestFirmwareInitKeepsListen(t *testing.T) {
	proj := t.TempDir()
	os.MkdirAll(filepath.Join(proj, "keys"), 0o700)
	os.WriteFile(filepath.Join(proj, "keys", "ramekin-sign.pub"), []byte("PEM"), 0o644)
	os.WriteFile(filepath.Join(proj, "ramekin.yaml"), []byte(`name: relay
platform: linux/amd64
source:
  mode: def
  def: relay.def
signing:
  key: keys/ramekin-sign.key
  pubkey: keys/ramekin-sign.pub
releases:
  github: example/relay
channels: [stable]
`), 0o644)
	t.Chdir(proj)

	parent := t.TempDir()
	cfgPath := filepath.Join(parent, "relay", "config.json")
	os.MkdirAll(filepath.Dir(cfgPath), 0o700)
	b, _ := json.Marshal(map[string]any{"Hostname": "relay", "Environment": []string{"GOOS=linux", "GOARCH=amd64"}, "KernelPackage": "github.com/gokrazy/kernel.amd64"})
	os.WriteFile(cfgPath, b, 0o600)
	if err := mergeGokrazy(cfgPath, []byte(`{"name":"relay","api_token":"secret","signing_pubkey":"PEM","listen":"127.0.0.1:8095"}`), "amd64"); err != nil {
		t.Fatal(err)
	}

	if err := firmwareInit([]string{"--from", "relay", "--gokrazy-dir", parent}); err != nil {
		t.Fatal(err)
	}
	d := readDevice(t, filepath.Join(parent, "relay-fleet", "config.json"))
	if d.Listen != "127.0.0.1:8095" {
		t.Fatalf("fleet listen = %q, want 127.0.0.1:8095", d.Listen)
	}
	if d.APIToken != "" || d.Name != "" {
		t.Fatalf("fleet image kept the device's identity: %+v", d)
	}
}
