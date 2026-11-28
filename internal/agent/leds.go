package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// LED modes an app can set (PUT /v1/leds/{name}).
const (
	LEDDefault = "default" // what the board does on its own (its trigger at boot)
	LEDOn      = "on"
	LEDOff     = "off"
	LEDBlink   = "blink" // fast: on and off every BlinkPeriod
)

// BlinkPeriod is how long a blinking LED stays on, then off.
var BlinkPeriod = 100 * time.Millisecond

// LEDs lets the app drive the board's LEDs (Linux LED class devices, in
// /sys/class/leds) through the agent socket, without access to /sys, which
// containers see read-only. The agent puts every LED back to its default
// whenever the app starts or stops, so an app that crashes can't leave one
// lit.
type LEDs struct {
	dir string
	log *log.Logger

	mu       sync.Mutex
	defaults map[string]string // name -> trigger at boot, e.g. "heartbeat"
	modes    map[string]string // name -> mode the app set
	blinking map[string]*blinker
}

// blinker is a running blink: close stop, then wait for done, so its last
// write can't land after the LED's next mode (writing brightness 0 would
// turn a restored trigger off).
type blinker struct{ stop, done chan struct{} }

// LEDStatus is one LED, for GET /v1/leds.
type LEDStatus struct {
	Name string `json:"name"` // e.g. "red:power"
	Mode string `json:"mode"`
}

// NewLEDs finds the LEDs in dir (/sys/class/leds) and remembers what each
// does now as its default. A board without LEDs has none.
func NewLEDs(dir string, logger *log.Logger) *LEDs {
	l := &LEDs{dir: dir, log: logger, defaults: map[string]string{}, modes: map[string]string{}, blinking: map[string]*blinker{}}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join(dir, e.Name(), "trigger"))
		if err != nil {
			continue
		}
		l.defaults[e.Name()] = selectedTrigger(string(b))
	}
	return l
}

// selectedTrigger returns the trigger shown in brackets: "none [heartbeat]
// netdev" -> "heartbeat".
func selectedTrigger(s string) string {
	for _, f := range strings.Fields(s) {
		if strings.HasPrefix(f, "[") && strings.HasSuffix(f, "]") {
			return f[1 : len(f)-1]
		}
	}
	return "none"
}

// List returns the LEDs, sorted by name.
func (l *LEDs) List() []LEDStatus {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]LEDStatus, 0, len(l.defaults))
	for name := range l.defaults {
		m := l.modes[name]
		if m == "" {
			m = LEDDefault
		}
		out = append(out, LEDStatus{Name: name, Mode: m})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

var errNoLED = errors.New("no such LED")

// Set puts LED name in mode.
func (l *LEDs) Set(name, mode string) error {
	switch mode {
	case LEDDefault, LEDOn, LEDOff, LEDBlink:
	default:
		return fmt.Errorf("mode %q: want default, on, off or blink", mode)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.defaults[name]; !ok {
		return errNoLED
	}
	return l.setLocked(name, mode)
}

func (l *LEDs) setLocked(name, mode string) error {
	if b, ok := l.blinking[name]; ok {
		close(b.stop)
		<-b.done
		delete(l.blinking, name)
	}
	if mode == LEDDefault {
		delete(l.modes, name)
		return l.write(name, "trigger", l.defaults[name])
	}
	if err := l.write(name, "trigger", "none"); err != nil {
		return err
	}
	l.modes[name] = mode
	switch mode {
	case LEDOn:
		return l.write(name, "brightness", "1")
	case LEDOff:
		return l.write(name, "brightness", "0")
	}
	// The kernel may lack the timer trigger, so blink by hand.
	b := &blinker{stop: make(chan struct{}), done: make(chan struct{})}
	l.blinking[name] = b
	go func() {
		defer close(b.done)
		t := time.NewTicker(BlinkPeriod)
		defer t.Stop()
		on := true
		for {
			l.write(name, "brightness", map[bool]string{true: "1", false: "0"}[on])
			select {
			case <-b.stop:
				return
			case <-t.C:
				on = !on
			}
		}
	}()
	return nil
}

// RestoreAll puts every LED the app changed back to its default.
func (l *LEDs) RestoreAll() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for name := range l.modes {
		if err := l.setLocked(name, LEDDefault); err != nil && l.log != nil {
			l.log.Printf("LED %s: %v", name, err)
		}
	}
}

func (l *LEDs) write(name, file, v string) error {
	return os.WriteFile(filepath.Join(l.dir, name, file), []byte(v), 0)
}

// Handler serves the LED endpoints of the agent socket:
//
//	GET /v1/leds          [{"name":"red:power","mode":"default"}, ...]
//	PUT /v1/leds/{name}   {"mode":"blink"}  (default, on, off or blink)
func (l *LEDs) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/leds", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(l.List())
	})
	mux.HandleFunc("PUT /v1/leds/{name}", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Mode string `json:"mode"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&body); err != nil {
			http.Error(w, "body: "+err.Error(), http.StatusBadRequest)
			return
		}
		switch err := l.Set(r.PathValue("name"), body.Mode); {
		case errors.Is(err, errNoLED):
			http.Error(w, err.Error(), http.StatusNotFound)
		case err != nil:
			http.Error(w, err.Error(), http.StatusBadRequest)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	return mux
}

// ListenAgentSocket opens the Unix socket path, which containers see at
// container.AgentSocket, replacing one left by an earlier run. Open it
// before the app starts, then serve it with ServeAgentSocket. Only the app
// can reach it: it isn't on the network.
func ListenAgentSocket(path string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	os.Remove(path)
	return net.Listen("unix", path)
}

// ServeAgentSocket serves h on ln until it fails.
func ServeAgentSocket(ln net.Listener, h http.Handler) error {
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
	return srv.Serve(ln)
}
