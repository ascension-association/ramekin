package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// DefaultDevicePath is where gokrazy's ExtraFileContents places the agent config.
const DefaultDevicePath = "/etc/ramekin/device.json"

// Device is the configuration of ramekind, the on-device agent.
//
// A fleet image's configuration leaves out Name, APIToken and AgeIdentity:
// each device then gets them when it is claimed, and keeps them on /perm
// (see package identity). A device built for one board (`ramekin device
// init`) has them here.
type Device struct {
	Name          string `json:"name,omitempty"`
	DataDir       string `json:"data_dir,omitempty"`
	Listen        string `json:"listen,omitempty"`
	APIToken      string `json:"api_token,omitempty"`
	SigningPubKey string `json:"signing_pubkey"`         // PEM
	AgeIdentity   string `json:"age_identity,omitempty"` // AGE-SECRET-KEY-1...

	Update    Update    `json:"update,omitempty"`
	Firmware  Firmware  `json:"firmware,omitempty"`
	Container Container `json:"container,omitempty"`
	Health    Health    `json:"health,omitempty"`
}

// Update configures channel updates. Devices only download over HTTPS and
// hold no storage credentials: manifests and images are signed, and images
// are encrypted, so any static host or CDN can serve them.
type Update struct {
	Enabled  bool     `json:"enabled"`
	Interval Duration `json:"interval,omitempty"`
	Channel  string   `json:"channel,omitempty"`
	// URL is the directory holding channel manifests; the device fetches
	// <URL>/<channel>.json.
	URL string `json:"url,omitempty"`
	// StatusURL, if set, receives a JSON status report (POST) after each check.
	StatusURL string `json:"status_url,omitempty"`
}

// Firmware configures over-the-air updates of the OS image itself (kernel,
// gokrazy and ramekind), published with `ramekin firmware publish`.
type Firmware struct {
	// Version is the firmware version this image was built as.
	Version string `json:"version,omitempty"`
	// URL is the directory of firmware channel manifests; empty disables
	// firmware updates.
	URL string `json:"url,omitempty"`
	// Channel defaults to Update.Channel, or "stable".
	Channel string `json:"channel,omitempty"`
	// SigningPubKey (PEM) verifies firmware. Official firmware, built for a
	// board rather than a project, is signed with its own key; empty means
	// the project's key (SigningPubKey of the device).
	SigningPubKey string `json:"signing_pubkey,omitempty"`
}

// Fleet reports whether this is a fleet image, whose devices are claimed.
func (d *Device) Fleet() bool { return d.APIToken == "" }

// Official reports whether this is official firmware for a board: an image
// with no project, whose devices learn their project when claimed.
func (d *Device) Official() bool { return d.SigningPubKey == "" && d.Firmware.SigningPubKey != "" }

// FirmwareChannel is the firmware channel the device follows.
func (d *Device) FirmwareChannel() string {
	if d.Firmware.Channel != "" {
		return d.Firmware.Channel
	}
	if d.Update.Channel != "" {
		return d.Update.Channel
	}
	return "stable"
}

// Settings are what a project decides about its devices: the key its apps
// are signed with, where they come from, and how they run. Official
// firmware has none, so a device gets them when it's claimed and keeps them
// on /perm; a device on an image built for its project keeps a copy of the
// image's.
type Settings struct {
	SigningPubKey string    `json:"signing_pubkey"`
	Update        Update    `json:"update,omitempty"`
	Container     Container `json:"container,omitempty"`
	Health        Health    `json:"health,omitempty"`
}

// Settings returns the device's project settings.
func (d *Device) Settings() Settings {
	return Settings{SigningPubKey: d.SigningPubKey, Update: d.Update, Container: d.Container, Health: d.Health}
}

// Apply sets the device's project settings, then fills in defaults and
// checks the result.
func (d *Device) Apply(s Settings) error {
	d.SigningPubKey, d.Update, d.Container, d.Health = s.SigningPubKey, s.Update, s.Container, s.Health
	d.applyDefaults()
	return d.validate()
}

type Container struct {
	Hostname string            `json:"hostname,omitempty"`
	Command  []string          `json:"command,omitempty"` // overrides the SIF runscript
	Env      map[string]string `json:"env,omitempty"`
	// Binds are "src:dst[:ro]". Relative sources are resolved against DataDir.
	Binds        []string `json:"binds,omitempty"`
	TmpfsSizeMB  int      `json:"tmpfs_size_mb,omitempty"`
	StopTimeout  Duration `json:"stop_timeout,omitempty"`
	RestartDelay Duration `json:"restart_delay,omitempty"`
}

type Health struct {
	// Grace is how long the container must stay up before it is considered started.
	Grace Duration `json:"grace,omitempty"`
	// HTTP, if set, must return 2xx before Timeout elapses.
	HTTP string `json:"http,omitempty"`
	// TCP, if set (host:port), must accept a connection before Timeout elapses.
	TCP string `json:"tcp,omitempty"`
	// Exec, if set, is run inside the container's filesystem and must exit 0
	// before Timeout elapses (e.g. ["pg_isready", "-h", "127.0.0.1"]).
	Exec    []string `json:"exec,omitempty"`
	Timeout Duration `json:"timeout,omitempty"`
	// Interval is how often the probes run again while the app runs, so an
	// app that hangs without exiting is restarted. Zero means 30s; negative
	// turns it off.
	Interval Duration `json:"interval,omitempty"`
	// Failures is how many probes in a row must fail before the app is
	// restarted; zero means 3.
	Failures int `json:"failures,omitempty"`
	// RebootAfter, if more than zero, reboots the device once the app has
	// been restarted this many times in a row for failing its probes, at
	// most once an hour.
	RebootAfter int `json:"reboot_after,omitempty"`
}

func (d *Device) applyDefaults() {
	if d.DataDir == "" {
		d.DataDir = "/perm/ramekin"
	}
	if d.Listen == "" {
		d.Listen = ":8095"
	}
	u := &d.Update
	if u.Interval == 0 {
		u.Interval = Duration(5 * time.Minute)
	}
	if u.Channel == "" {
		u.Channel = "stable"
	}
	c := &d.Container
	if c.Binds == nil {
		c.Binds = []string{"data:/data", "/dev:/dev"}
	}
	if c.TmpfsSizeMB == 0 {
		c.TmpfsSizeMB = 64
	}
	if c.StopTimeout == 0 {
		c.StopTimeout = Duration(10 * time.Second)
	}
	if c.RestartDelay == 0 {
		c.RestartDelay = Duration(2 * time.Second)
	}
	h := &d.Health
	if h.Grace == 0 {
		h.Grace = Duration(15 * time.Second)
	}
	if h.Timeout == 0 {
		h.Timeout = Duration(2 * time.Minute)
	}
}

func (d *Device) validate() error {
	if d.SigningPubKey == "" && d.Firmware.SigningPubKey == "" {
		return errors.New("signing_pubkey is required: unsigned images are never run")
	}
	if d.Update.Enabled {
		if !strings.HasPrefix(d.Update.URL, "https://") && !strings.HasPrefix(d.Update.URL, "http://") {
			return errors.New("update.url (an http(s) URL) is required when updates are enabled")
		}
		if d.AgeIdentity == "" && !d.Fleet() {
			return errors.New("age_identity is required when updates are enabled")
		}
	}
	if d.Health.Failures < 0 || d.Health.RebootAfter < 0 {
		return errors.New("health.failures and health.reboot_after can't be negative")
	}
	if len(d.Health.Exec) > 0 && d.Health.Exec[0] == "" {
		return errors.New("health.exec: command must not be empty")
	}
	for _, b := range d.Container.Binds {
		if _, err := ParseBind(b); err != nil {
			return err
		}
	}
	return nil
}

// LoadSettings reads settings saved on the device; nil if there are none.
func LoadSettings(path string) (*Settings, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s Settings
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &s, nil
}

func LoadDevice(path string) (*Device, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseDevice(b)
}

func ParseDevice(b []byte) (*Device, error) {
	var d Device
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return nil, err
	}
	d.applyDefaults()
	if err := d.validate(); err != nil {
		return nil, err
	}
	return &d, nil
}

type Bind struct {
	Src, Dst string
	ReadOnly bool
}

func ParseBind(s string) (Bind, error) {
	parts := strings.Split(s, ":")
	var b Bind
	switch len(parts) {
	case 3:
		if parts[2] != "ro" && parts[2] != "rw" {
			return b, fmt.Errorf("bind %q: option must be ro or rw", s)
		}
		b.ReadOnly = parts[2] == "ro"
		fallthrough
	case 2:
		b.Src, b.Dst = parts[0], parts[1]
	default:
		return b, fmt.Errorf("bind %q: want src:dst[:ro]", s)
	}
	if b.Src == "" || !strings.HasPrefix(b.Dst, "/") {
		return b, fmt.Errorf("bind %q: destination must be absolute", s)
	}
	return b, nil
}

// Duration is a time.Duration that (un)marshals as a string like "30s".
type Duration time.Duration

func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(d).String())
}

func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}
