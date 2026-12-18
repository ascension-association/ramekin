package agent

import (
	"encoding/json"
	"net/http"
	"runtime/debug"
	"sync/atomic"
)

// Versions is what GET /v1/version on the agent socket answers: what the
// device runs, so an app can report it (a relay in its libp2p user agent,
// say) where the device API, often on loopback only, can't be reached.
type Versions struct {
	Ramekind string `json:"ramekind,omitempty"` // e.g. "v0.4.6"
	Release  string `json:"release,omitempty"`  // the app's running release
	Channel  string `json:"channel,omitempty"`  // the release channel it follows
	Firmware string `json:"firmware,omitempty"` // the running firmware
	// FirmwarePending is firmware installed and waiting for its test boot.
	FirmwarePending string `json:"firmware_pending,omitempty"`
}

// VersionSource answers GET /v1/version once ramekind knows its versions
// (Set); until then the endpoint answers 503.
type VersionSource struct {
	fn atomic.Pointer[func() Versions]
}

// Set makes f the source of the versions.
func (v *VersionSource) Set(f func() Versions) { v.fn.Store(&f) }

// Get returns the versions, and false before Set.
func (v *VersionSource) Get() (Versions, bool) {
	f := v.fn.Load()
	if f == nil {
		return Versions{}, false
	}
	return (*f)(), true
}

// RamekindVersion is the version of this ramekind's module, e.g. "v0.4.6";
// "" for a development build.
func RamekindVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return ""
}

// AgentHandler is the agent socket's API: the LEDs (leds, see
// LEDs.Handler) and GET /v1/version from versions.
func AgentHandler(leds http.Handler, versions *VersionSource) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/version", func(w http.ResponseWriter, r *http.Request) {
		v, ok := versions.Get()
		if !ok {
			http.Error(w, "starting", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	})
	mux.Handle("/", leds)
	return mux
}
