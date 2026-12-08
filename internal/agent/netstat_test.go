package agent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNetPorts(t *testing.T) {
	sys := t.TempDir()
	write := func(path, s string) {
		p := filepath.Join(sys, "class/net", path)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s+"\n"), 0o600)
	}
	// eth1: a linked port with counters.
	os.MkdirAll(filepath.Join(sys, "class/net/eth1/device"), 0o755)
	write("eth1/carrier", "1")
	write("eth1/speed", "1000")
	write("eth1/duplex", "full")
	write("eth1/mtu", "1500")
	write("eth1/carrier_changes", "4")
	write("eth1/statistics/rx_packets", "1000")
	write("eth1/statistics/rx_missed_errors", "17")
	write("eth1/statistics/rx_crc_errors", "2")
	// eth0: no cable. Reading speed fails then, as on Linux.
	os.MkdirAll(filepath.Join(sys, "class/net/eth0/device"), 0o755)
	write("eth0/carrier", "0")
	write("eth0/duplex", "unknown")
	// br0: virtual, skipped.
	write("br0/carrier", "1")

	got := netPorts(sys)
	if len(got) != 2 || got[0].Name != "eth0" || got[1].Name != "eth1" {
		t.Fatalf("ports = %+v", got)
	}
	if e := got[0]; e.Up || e.SpeedMbps != 0 || e.Duplex != "" {
		t.Errorf("eth0 = %+v, want down with no speed or duplex", e)
	}
	e := got[1]
	if !e.Up || e.SpeedMbps != 1000 || e.Duplex != "full" || e.MTU != 1500 || e.CarrierFlaps != 4 ||
		e.RxPackets != 1000 || e.RxMissed != 17 || e.RxCRC != 2 || e.TxDropped != 0 {
		t.Errorf("eth1 = %+v", e)
	}
	if netPorts(filepath.Join(sys, "missing")) != nil {
		t.Error("reported ports without a /sys/class/net")
	}
}

func TestParseSoftnet(t *testing.T) {
	b := []byte("0000a000 00000002 00000010 00000000\n0000b000 0000000a 00000001 00000000\nbogus\n")
	d, s := parseSoftnet(b)
	if d != 12 || s != 17 {
		t.Fatalf("got dropped %d squeezed %d, want 12 17", d, s)
	}
}
