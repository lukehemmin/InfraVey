//go:build linux

package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"

	"infra.local/infravey/proto/agentv1"
)

func TestSampleKeepsUnavailableFieldsAbsent(t *testing.T) {
	cpuCalls := 0
	c := &collector{
		cpu: func(_ context.Context, percpu bool) ([]cpu.TimesStat, error) {
			if percpu {
				t.Fatal("expected aggregate CPU")
			}
			cpuCalls++
			switch cpuCalls {
			case 1:
				return []cpu.TimesStat{{User: 10, Idle: 20, Guest: 100}}, nil
			case 2:
				return []cpu.TimesStat{{User: 12, Idle: 26, Guest: 110}}, nil
			case 3:
				return nil, errors.New("CPU missing")
			default:
				return []cpu.TimesStat{{User: 15, Idle: 27}}, nil
			}
		},
		mem: func(context.Context) (*mem.VirtualMemoryStat, error) {
			return nil, errors.New("memory missing")
		},
		disk: func(_ context.Context, path string) (*disk.UsageStat, error) {
			if path != "/" {
				t.Fatalf("unexpected filesystem %q", path)
			}
			return &disk.UsageStat{Total: 100, Used: 0}, nil
		},
		net: func(_ context.Context, pernic bool) ([]net.IOCountersStat, error) {
			if !pernic {
				t.Fatal("expected interface counters")
			}
			return []net.IOCountersStat{
				{Name: "lo", BytesRecv: 50, BytesSent: 60},
				{Name: "eth0", BytesRecv: 12, BytesSent: 18},
				{Name: "eth1", BytesRecv: 11, BytesSent: 15},
			}, nil
		},
	}
	ctx := context.Background()
	first := c.sample(ctx)
	if first.CpuPercent != nil || first.MemoryTotalBytes != nil || first.MemoryUsedBytes != nil {
		t.Fatal("unavailable fields should be absent")
	}
	if first.DiskTotalBytes == nil || *first.DiskTotalBytes != 100 || first.DiskUsedBytes == nil || *first.DiskUsedBytes != 0 {
		t.Fatal("filesystem totals and a measured zero should be present")
	}
	if first.GetNetworkRxBytes() != 23 || first.GetNetworkTxBytes() != 33 {
		t.Fatal("unexpected non-loopback network totals")
	}
	if got := c.sample(ctx).GetCpuPercent(); got != 25 {
		t.Fatalf("CPU usage = %v, want 25", got)
	}
	if c.sample(ctx).CpuPercent != nil || c.sample(ctx).CpuPercent != nil {
		t.Fatal("unavailable and first recovered CPU samples should be absent")
	}
}

func TestNetworkDeltasHandleResetsAndInterfaceChanges(t *testing.T) {
	base := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	var at time.Time
	var ifaces []net.IOCountersStat
	c := &collector{
		net:      func(context.Context, bool) ([]net.IOCountersStat, error) { return ifaces, nil },
		physical: func(name string) bool { return name == "eth0" || name == "eth1" },
		now:      func() time.Time { return at },
	}
	step := func(offset time.Duration, list ...net.IOCountersStat) *agentv1.Sample {
		at, ifaces = base.Add(offset), list
		s := &agentv1.Sample{}
		c.network(context.Background(), s)
		return s
	}
	nic := func(name string, rx, tx uint64) net.IOCountersStat {
		return net.IOCountersStat{Name: name, BytesRecv: rx, BytesSent: tx}
	}
	delta := func(s *agentv1.Sample) (uint64, uint64, uint32, bool) {
		if s.NetworkRxDeltaBytes == nil {
			if s.NetworkTxDeltaBytes != nil || s.NetworkDeltaMs != nil {
				t.Fatal("delta fields must be set together")
			}
			return 0, 0, 0, false
		}
		return s.GetNetworkRxDeltaBytes(), s.GetNetworkTxDeltaBytes(), s.GetNetworkDeltaMs(), true
	}

	// Docker bridge and veth traffic is already counted on eth0.
	first := step(0, nic("lo", 9, 9), nic("eth0", 1000, 500), nic("docker0", 70, 70), nic("veth1", 80, 80))
	if first.GetNetworkRxBytes() != 1000 || first.GetNetworkTxBytes() != 500 {
		t.Fatalf("counters should cover physical NICs only, got %d/%d", first.GetNetworkRxBytes(), first.GetNetworkTxBytes())
	}
	if _, _, _, ok := delta(first); ok {
		t.Fatal("first sample has no baseline")
	}
	if rx, tx, ms, ok := delta(step(5*time.Second, nic("eth0", 1600, 800), nic("docker0", 0, 0))); !ok || rx != 600 || tx != 300 || ms != 5000 {
		t.Fatalf("delta = %d/%d over %dms (ok=%v), want 600/300 over 5000ms", rx, tx, ms, ok)
	}
	// eth1 appears with a large counter: no baseline, so it adds nothing yet.
	if rx, _, _, ok := delta(step(10*time.Second, nic("eth0", 1700, 800), nic("eth1", 1<<40, 0))); !ok || rx != 100 {
		t.Fatalf("new interface must not inflate the delta, got %d", rx)
	}
	// eth0 counter restarted (driver reload): bytes since restart; eth1 grew by 50.
	if rx, _, _, ok := delta(step(15*time.Second, nic("eth0", 40, 10), nic("eth1", 1<<40+50, 0))); !ok || rx != 90 {
		t.Fatalf("reset interface should count bytes since restart, got %d", rx)
	}
	// eth1 removed: summed counters drop, but the delta stays non-negative.
	s := step(20*time.Second, nic("eth0", 140, 20))
	if rx, _, _, ok := delta(s); !ok || rx != 100 || s.GetNetworkRxBytes() != 140 {
		t.Fatalf("removed interface: delta %d counters %d", rx, s.GetNetworkRxBytes())
	}
	// A gap longer than 60s gives counters but no delta; the next sample resumes.
	if _, _, _, ok := delta(step(90*time.Second, nic("eth0", 900, 20))); ok {
		t.Fatal("no delta across a gap longer than 60s")
	}
	if rx, _, _, ok := delta(step(95*time.Second, nic("eth0", 950, 20))); !ok || rx != 50 {
		t.Fatalf("delta after gap = %d, want 50", rx)
	}
	// A read failure drops the baseline instead of spanning the failure.
	c.net = func(context.Context, bool) ([]net.IOCountersStat, error) { return nil, errors.New("proc unavailable") }
	if s := step(100 * time.Second); s.NetworkRxBytes != nil {
		t.Fatal("failed read must leave counters absent")
	}
	c.net = func(context.Context, bool) ([]net.IOCountersStat, error) { return ifaces, nil }
	if _, _, _, ok := delta(step(105*time.Second, nic("eth0", 990, 20))); ok {
		t.Fatal("no delta right after a failed read")
	}
	// Containers without a physical NIC fall back to non-loopback interfaces.
	c.physical = func(string) bool { return false }
	if s := step(110*time.Second, nic("lo", 1, 1), nic("eth0", 1000, 30)); s.GetNetworkRxBytes() != 1000 || s.GetNetworkRxDeltaBytes() != 10 {
		t.Fatalf("fallback counters %d delta %d", s.GetNetworkRxBytes(), s.GetNetworkRxDeltaBytes())
	}
	// Only loopback: nothing measurable, so nothing is reported.
	if s := step(115*time.Second, nic("lo", 5, 5)); s.NetworkRxBytes != nil || s.NetworkRxDeltaBytes != nil {
		t.Fatal("loopback-only host must report network as unavailable")
	}
}

func TestHasDeviceRejectsPathNames(t *testing.T) {
	for _, name := range []string{"", ".", "..", "../lo", "a/b"} {
		if hasDevice(name) {
			t.Fatalf("hasDevice(%q) = true", name)
		}
	}
	if hasDevice("lo") {
		t.Fatal("loopback has no backing device")
	}
}
