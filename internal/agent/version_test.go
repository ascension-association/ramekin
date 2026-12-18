package agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAgentVersion(t *testing.T) {
	var vs VersionSource
	leds := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) })
	h := AgentHandler(leds, &vs)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	if w := get("/v1/version"); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("before Set: %d, want 503", w.Code)
	}
	vs.Set(func() Versions { return Versions{Ramekind: "v0.4.6", Release: "0.2.1", Firmware: "1.0.1"} })
	w := get("/v1/version")
	var got Versions
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Firmware != "1.0.1" || got.Release != "0.2.1" {
		t.Fatalf("after Set: %d %s", w.Code, w.Body)
	}
	if w := get("/v1/leds"); w.Code != http.StatusTeapot {
		t.Errorf("/v1/leds: %d, want the LEDs handler", w.Code)
	}
}
