package agent

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeLEDs makes a /sys/class/leds with red:power (heartbeat) and
// green:lan (none).
func fakeLEDs(t *testing.T) string {
	dir := t.TempDir()
	for name, trig := range map[string]string{"red:power": "none timer [heartbeat] netdev\n", "green:lan": "[none] heartbeat netdev\n"} {
		d := filepath.Join(dir, name)
		os.Mkdir(d, 0o755)
		os.WriteFile(filepath.Join(d, "trigger"), []byte(trig), 0o644)
		os.WriteFile(filepath.Join(d, "brightness"), []byte("0"), 0o644)
	}
	return dir
}

func read(t *testing.T, dir, name, file string) string {
	b, err := os.ReadFile(filepath.Join(dir, name, file))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestLEDs(t *testing.T) {
	dir := fakeLEDs(t)
	l := NewLEDs(dir, nil)
	if got := l.List(); len(got) != 2 || got[0] != (LEDStatus{"green:lan", "default"}) || got[1] != (LEDStatus{"red:power", "default"}) {
		t.Fatalf("List = %+v", got)
	}

	if err := l.Set("red:power", LEDOn); err != nil {
		t.Fatal(err)
	}
	if read(t, dir, "red:power", "trigger") != "none" || read(t, dir, "red:power", "brightness") != "1" {
		t.Error("on: not lit")
	}
	l.Set("red:power", LEDOff)
	if read(t, dir, "red:power", "brightness") != "0" {
		t.Error("off: lit")
	}

	BlinkPeriod = 5 * time.Millisecond
	defer func() { BlinkPeriod = 100 * time.Millisecond }()
	l.Set("red:power", LEDBlink)
	seen := map[string]bool{}
	for deadline := time.Now().Add(2 * time.Second); len(seen) < 2 && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		// The blinker truncates the file before writing it, so a read can
		// catch it empty: that's neither on nor off.
		if b := read(t, dir, "red:power", "brightness"); b != "" {
			seen[b] = true
		}
	}
	if !seen["0"] || !seen["1"] {
		t.Errorf("blink: saw %v", seen)
	}
	if got := l.List()[1].Mode; got != LEDBlink {
		t.Errorf("mode = %s", got)
	}

	// Restoring stops the blink for good and puts the trigger back.
	l.RestoreAll()
	if read(t, dir, "red:power", "trigger") != "heartbeat" {
		t.Errorf("restored trigger = %q", read(t, dir, "red:power", "trigger"))
	}
	os.WriteFile(filepath.Join(dir, "red:power", "brightness"), []byte("x"), 0o644)
	time.Sleep(20 * BlinkPeriod)
	if got := read(t, dir, "red:power", "brightness"); got != "x" {
		t.Errorf("blink kept writing after restore: %q", got)
	}
	if got := l.List()[1].Mode; got != LEDDefault {
		t.Errorf("mode after restore = %s", got)
	}

	for _, bad := range []struct{ name, mode string }{{"nope", LEDOn}, {"../red:power", LEDOn}, {"red:power", "disco"}} {
		if err := l.Set(bad.name, bad.mode); err == nil {
			t.Errorf("Set(%q, %q) accepted", bad.name, bad.mode)
		}
	}
}

func TestLEDsNone(t *testing.T) {
	l := NewLEDs(filepath.Join(t.TempDir(), "missing"), nil)
	if len(l.List()) != 0 {
		t.Error("LEDs on a board without any")
	}
	l.RestoreAll()
}

func TestLEDsHandler(t *testing.T) {
	dir := fakeLEDs(t)
	srv := httptest.NewServer(NewLEDs(dir, nil).Handler())
	defer srv.Close()
	put := func(name, body string) int {
		req, _ := http.NewRequest(http.MethodPut, srv.URL+"/v1/leds/"+name, strings.NewReader(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := put("red:power", `{"mode":"on"}`); code != http.StatusNoContent {
		t.Errorf("PUT on: %d", code)
	}
	if read(t, dir, "red:power", "brightness") != "1" {
		t.Error("not lit")
	}
	if code := put("nope", `{"mode":"on"}`); code != http.StatusNotFound {
		t.Errorf("unknown LED: %d", code)
	}
	if code := put("red:power", `{"mode":"disco"}`); code != http.StatusBadRequest {
		t.Errorf("bad mode: %d", code)
	}
	if code := put("red:power", `junk`); code != http.StatusBadRequest {
		t.Errorf("bad body: %d", code)
	}
	resp, err := http.Get(srv.URL + "/v1/leds")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var ls []LEDStatus
	json.NewDecoder(resp.Body).Decode(&ls)
	if len(ls) != 2 || ls[1] != (LEDStatus{"red:power", "on"}) {
		t.Errorf("GET = %+v", ls)
	}
}

func TestAgentSocket(t *testing.T) {
	// Unix socket paths are short (108 bytes), so not t.TempDir.
	dir, err := os.MkdirTemp("", "rk")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "a", "agent.sock")
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, nil, 0o600) // left by an earlier run
	ln, err := ListenAgentSocket(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go ServeAgentSocket(ln, NewLEDs(fakeLEDs(t), nil).Handler())
	c := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}}}
	resp, err := c.Get("http://agent/v1/leds")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status %d", resp.StatusCode)
	}
}
