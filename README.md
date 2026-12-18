<img width="300" height="300" alt="ramekin-logo" src="https://github.com/user-attachments/assets/e01a5f6e-1994-4a81-bebd-443445d43709" />

# Ramekin

Secure application development, deployment, and update platform

> **ramekin** (_noun_, /ˈræm.ɪ.kɪn/): a small dish for baking and serving a single portion.
>
> That's the idea behind the name: each device is a small container that holds one app and serves it, and nothing else.

Ramekin turns a small board (a Raspberry Pi, a mini PC, or similar) into an appliance that runs one app in a container. The app can be written in any language, and it can be one you already have or one you write from scratch. You build the app on your computer, push it to the device to try it, then publish it to a whole fleet. Every device updates itself safely.

- **Safe updates.** A new version must prove it's healthy before it replaces the old one. If it doesn't, the device rolls back on its own.
- **Secure by default.** Every release is signed with ECDSA P-384 and post-quantum ML-DSA-87, both required (the image inside carries the P-384 signature too), and scanned for known vulnerabilities; fleet releases are encrypted to post-quantum hybrid age keys.
- **Tiny devices.** Built on [gokrazy](https://gokrazy.org), a read-only OS with a Linux kernel and only 4 executables – init, ntp, dhcp, and randomd – no shell, package manager, or [vulnerable bloat](https://cloud.google.com/blog/topics/threat-intelligence/vulnerability-discovery-and-exploitation-trends-in-the-ai-era). Ramekin is even [smaller than Talos Linux](https://www.siderolabs.com/blog/there-are-only-12-binaries-in-talos-linux) – just the OS, `ramekind` daemon, a lock screen utility, and your app container! Your app's container holds only what you put in it, which could be as small as a single binary from scratch.
- **Simple tooling.** Describe your app in an [Apptainer](https://apptainer.org) definition file (a Dockerfile converts in minutes), or build it interactively in a shell. Apptainer is the only container tool you need.

For how Ramekin compares with Mender, balena, RAUC, Talos and similar tools, see [ALTERNATIVES.md](ALTERNATIVES.md).

## Get started

The [Quick start](https://github.com/ascension-association/ramekin/wiki/Quick-start) takes a [NanoPi R76S](https://www.friendlyelec.com/index.php?route=product/product&product_id=308) from out of the box to running your first app in about 10 minutes. You need a Linux computer with [Go](https://go.dev/dl/) and [Apptainer](https://apptainer.org/docs/admin/main/installation.html#install-from-pre-built-packages). Install the CLI and the vulnerability scanners, [`syft`](https://github.com/anchore/syft) and [`grype`](https://github.com/anchore/grype), which Ramekin runs on every build:

```sh
go install github.com/ascension-association/ramekin/cmd/ramekin@latest
go install github.com/anchore/syft/cmd/syft@latest
go install github.com/anchore/grype/cmd/grype@latest
```

`ramekin build` and `ramekin push` stop with an error if either scanner is missing. `--no-scan` skips the scan, but don't use it for anything you ship: the scan is what keeps known vulnerabilities off your devices.

To update later, run `ramekin update`. `ramekin version` shows which version you have, and other commands mention it when a newer release is out.

## Fleet dashboard

`ramekin --dashboard` opens a web page showing every device in the project's `.ramekin/devices`. It refreshes every 5 seconds.

```sh
ramekin --dashboard                         # http://127.0.0.1:8099/, opened in your browser
```

<img src="docs/dashboard-demo.svg" alt="Example of the Ramekin fleet dashboard: three device cards, garage-02 unhealthy because its app isn't running, porch-03 offline with its disk nearly full, and kitchen-01 healthy. Each card lists the running release and two earlier ones with Switch buttons, plus CPU, memory and disk meters." width="100%">

_Example with sample data: a three-device fleet. Devices with problems are listed first._

What each device card shows, switching versions, and how the dashboard stays secure are covered in [Ship to a fleet of devices](https://github.com/ascension-association/ramekin/wiki/Ship-to-a-fleet-of-devices#fleet-dashboard).

## Board LEDs and versions for your app

Containers see `/sys` read-only, so an app can't drive the board's LEDs
directly. Instead, ramekind serves a small HTTP API on a Unix socket in the
container, at the path in `$RAMEKIN_AGENT_SOCKET`
(`/.ramekin/agent/agent.sock`). It isn't on the network.

```sh
curl --unix-socket "$RAMEKIN_AGENT_SOCKET" http://agent/v1/leds
# [{"name":"green:lan","mode":"default"},{"name":"red:power","mode":"default"}]
curl --unix-socket "$RAMEKIN_AGENT_SOCKET" -X PUT -d '{"mode":"blink"}' http://agent/v1/leds/red:power
```

The same socket says what the device runs, for an app to report where
the device API (often on loopback only) can't be reached (ramekind v0.4.6
and later):

```sh
curl --unix-socket "$RAMEKIN_AGENT_SOCKET" http://agent/v1/version
# {"ramekind":"v0.4.6","release":"0.2.1","channel":"stable","firmware":"1.0.1"}
```

`firmware_pending` is there while new firmware waits for its test boot.

LED names are the board's (`/sys/class/leds`). `mode` is `default` (what
the board does on its own, e.g. a heartbeat), `on`, `off` or `blink` (fast).
ramekind puts every LED back to `default` whenever the app starts or stops,
so a crashed app can't leave one lit. Firmware with ramekind v0.3.15 or
later has this API; on older firmware the variable isn't set.

## Learn more

Guides and reference live in the [wiki](https://github.com/ascension-association/ramekin/wiki). You don't need any of them to get started.

**Getting started**

- [Quick start](https://github.com/ascension-association/ramekin/wiki/Quick-start)

**Examples**

- [Web Page Example](https://github.com/ascension-association/ramekin/wiki/Web-Page-Example)
- [Advanced Example](https://github.com/ascension-association/ramekin/wiki/Advanced-Example)
- [Persistent Overlay Example](https://github.com/ascension-association/ramekin/wiki/Persistent-Overlay-Example)

**How it works**

- [How Ramekin works](https://github.com/ascension-association/ramekin/wiki/How-Ramekin-works)
- [How updates and automatic rollback work](https://github.com/ascension-association/ramekin/wiki/How-updates-and-automatic-rollback-work)
- [Security model](https://github.com/ascension-association/ramekin/wiki/Security-model)
- [Limitations and notes](https://github.com/ascension-association/ramekin/wiki/Limitations-and-notes)

**Shipping and devices**

- [Ship to a fleet of devices](https://github.com/ascension-association/ramekin/wiki/Ship-to-a-fleet-of-devices)
- [Official firmware for your board](https://github.com/ascension-association/ramekin/wiki/Official-firmware-for-your-board)
- [Fleet image, claiming and firmware updates](https://github.com/ascension-association/ramekin/wiki/Fleet-image-claiming-and-firmware-updates)
- [Choosing a health check](https://github.com/ascension-association/ramekin/wiki/Choosing-a-health-check)
- [Changing device settings](https://github.com/ascension-association/ramekin/wiki/Changing-device-settings)
- [Ports, the gokrazy dashboard, and finding your device](https://github.com/ascension-association/ramekin/wiki/Ports-the-gokrazy-dashboard-and-finding-your-device)
- [Already have a gokrazy device?](https://github.com/ascension-association/ramekin/wiki/Already-have-a-gokrazy-device)

**Building images**

- [Building with a definition file or a persistent overlay](https://github.com/ascension-association/ramekin/wiki/Building-with-a-definition-file-or-a-persistent-overlay)
- [Converting a Dockerfile or container image](https://github.com/ascension-association/ramekin/wiki/Converting-a-Dockerfile-or-container-image)
- [Vulnerability scanning and alerts](https://github.com/ascension-association/ramekin/wiki/Vulnerability-scanning-and-alerts)

**Project**

- [Contributing](https://github.com/ascension-association/ramekin/wiki/Contributing)
