package agent

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// NetPort is one physical network port: its link and its packet counters
// since boot, from /sys/class/net. The drop and error counters show where a
// device loses packets: RxMissed when the port ran out of receive buffers
// (bursts arriving faster than they're taken in), RxCRC and RxFrame on a bad
// cable or a link that negotiated poorly.
type NetPort struct {
	Name      string `json:"name"`
	Up        bool   `json:"up"`                   // carrier: a cable is connected and the link is up
	SpeedMbps int    `json:"speed_mbps,omitempty"` // negotiated speed; 0 when down or unknown
	Duplex    string `json:"duplex,omitempty"`     // "full" or "half"
	MTU       int    `json:"mtu,omitempty"`

	RxPackets    uint64 `json:"rx_packets"`
	TxPackets    uint64 `json:"tx_packets"`
	RxDropped    uint64 `json:"rx_dropped"`
	RxMissed     uint64 `json:"rx_missed"`
	RxErrors     uint64 `json:"rx_errors"`
	RxCRC        uint64 `json:"rx_crc_errors"`
	RxFrame      uint64 `json:"rx_frame_errors"`
	RxFIFO       uint64 `json:"rx_fifo_errors"`
	RxOver       uint64 `json:"rx_over_errors"`
	TxDropped    uint64 `json:"tx_dropped"`
	TxErrors     uint64 `json:"tx_errors"`
	TxCarrier    uint64 `json:"tx_carrier_errors"`
	Collisions   uint64 `json:"collisions"`
	CarrierFlaps uint64 `json:"carrier_changes"` // link went down or up, since boot
}

// netPorts reads the physical ports under sys/class/net: those backed by a
// device, so not loopback, bridges or virtual links. Sorted by name.
func netPorts(sys string) []NetPort {
	dir := filepath.Join(sys, "class/net")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var ports []NetPort
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if _, err := os.Stat(filepath.Join(p, "device")); err != nil {
			continue
		}
		port := NetPort{Name: e.Name()}
		port.Up = readSys(p, "carrier") == "1"
		if port.Up {
			if v, err := strconv.Atoi(readSys(p, "speed")); err == nil && v > 0 {
				port.SpeedMbps = v
			}
			if d := readSys(p, "duplex"); d == "full" || d == "half" {
				port.Duplex = d
			}
		}
		port.MTU, _ = strconv.Atoi(readSys(p, "mtu"))
		port.CarrierFlaps = readUint(p, "carrier_changes")
		s := filepath.Join(p, "statistics")
		port.RxPackets = readUint(s, "rx_packets")
		port.TxPackets = readUint(s, "tx_packets")
		port.RxDropped = readUint(s, "rx_dropped")
		port.RxMissed = readUint(s, "rx_missed_errors")
		port.RxErrors = readUint(s, "rx_errors")
		port.RxCRC = readUint(s, "rx_crc_errors")
		port.RxFrame = readUint(s, "rx_frame_errors")
		port.RxFIFO = readUint(s, "rx_fifo_errors")
		port.RxOver = readUint(s, "rx_over_errors")
		port.TxDropped = readUint(s, "tx_dropped")
		port.TxErrors = readUint(s, "tx_errors")
		port.TxCarrier = readUint(s, "tx_carrier_errors")
		port.Collisions = readUint(s, "collisions")
		ports = append(ports, port)
	}
	sort.Slice(ports, func(i, j int) bool { return ports[i].Name < ports[j].Name })
	return ports
}

// parseSoftnet sums, over all CPUs, the packets the kernel dropped because a
// CPU's input backlog was full, and the times it stopped taking packets in
// with work left (its budget ran out), from /proc/net/softnet_stat.
func parseSoftnet(b []byte) (dropped, squeezed uint64) {
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		d, err1 := strconv.ParseUint(f[1], 16, 32)
		s, err2 := strconv.ParseUint(f[2], 16, 32)
		if err1 != nil || err2 != nil {
			continue
		}
		dropped += d
		squeezed += s
	}
	return dropped, squeezed
}

func readSys(dir, name string) string {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readUint(dir, name string) uint64 {
	v, _ := strconv.ParseUint(readSys(dir, name), 10, 64)
	return v
}
