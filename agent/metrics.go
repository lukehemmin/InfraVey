//go:build linux

package main

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"

	"infra.local/infravey/proto/agentv1"
)

type collector struct {
	cpu  func(context.Context, bool) ([]cpu.TimesStat, error)
	mem  func(context.Context) (*mem.VirtualMemoryStat, error)
	disk func(context.Context, string) (*disk.UsageStat, error)
	net  func(context.Context, bool) ([]net.IOCountersStat, error)

	// physical reports whether an interface is backed by a device (a NIC).
	physical func(name string) bool
	now      func() time.Time

	previous     cpu.TimesStat
	havePrevious bool

	netPrevious   map[string]netCounters
	netPreviousAt time.Time
}

type netCounters struct{ rx, tx uint64 }

// maxNetDeltaInterval bounds how long a byte delta may span. Longer gaps
// (agent stopped or suspended) report no delta rather than one averaged
// over time the agent did not observe.
const maxNetDeltaInterval = 60 * time.Second

func newCollector() *collector {
	return &collector{cpu: cpu.TimesWithContext, mem: mem.VirtualMemoryWithContext,
		disk: disk.UsageWithContext, net: net.IOCountersWithContext,
		physical: hasDevice, now: time.Now}
}

// hasDevice is true for interfaces with a backing device (physical NICs,
// virtio). Bridges, veth pairs, VLANs, bonds, tunnels and WireGuard have
// none; their traffic also crosses a physical NIC, so counting them would
// count the same bytes more than once.
func hasDevice(name string) bool {
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name {
		return false
	}
	_, err := os.Stat(filepath.Join("/sys/class/net", name, "device"))
	return err == nil
}

func (c *collector) sample(ctx context.Context) *agentv1.Sample {
	s := &agentv1.Sample{}
	s.CpuPercent = c.cpuPercent(ctx)
	if v, err := c.mem(ctx); err == nil && v != nil && v.Total > 0 && v.Used <= v.Total {
		s.MemoryTotalBytes, s.MemoryUsedBytes = &v.Total, &v.Used
	}
	if v, err := c.disk(ctx, "/"); err == nil && v != nil && v.Total > 0 && v.Used <= v.Total {
		s.DiskTotalBytes, s.DiskUsedBytes = &v.Total, &v.Used
	}
	c.network(ctx, s)
	return s
}

// network sets cumulative counters and per-interface byte deltas. Only
// interfaces seen in both samples contribute to a delta; a counter that went
// backwards restarted from zero (driver reload, wrap), so its current value
// is the bytes since the restart.
func (c *collector) network(ctx context.Context, s *agentv1.Sample) {
	v, err := c.net(ctx, true)
	at := time.Now()
	if c.now != nil {
		at = c.now()
	}
	previous, previousAt := c.netPrevious, c.netPreviousAt
	c.netPrevious = nil
	if err != nil {
		return
	}
	current := countedInterfaces(v, c.physical)
	if len(current) == 0 {
		return
	}
	c.netPrevious, c.netPreviousAt = current, at
	var rx, tx uint64
	for _, n := range current {
		if !addInto(&rx, n.rx) || !addInto(&tx, n.tx) {
			return
		}
	}
	s.NetworkRxBytes, s.NetworkTxBytes = &rx, &tx

	elapsed := at.Sub(previousAt)
	if previous == nil || elapsed <= 0 || elapsed > maxNetDeltaInterval {
		return
	}
	var drx, dtx uint64
	for name, n := range current {
		p, ok := previous[name]
		if !ok {
			continue // No baseline yet for a new interface.
		}
		if !addInto(&drx, counterDelta(p.rx, n.rx)) || !addInto(&dtx, counterDelta(p.tx, n.tx)) {
			return
		}
	}
	ms := uint32(elapsed.Milliseconds())
	if ms == 0 {
		return
	}
	s.NetworkRxDeltaBytes, s.NetworkTxDeltaBytes, s.NetworkDeltaMs = &drx, &dtx, &ms
}

// countedInterfaces returns physical NICs, or every non-loopback interface
// when there are none (containers and some VMs only have virtual ones).
func countedInterfaces(all []net.IOCountersStat, physical func(string) bool) map[string]netCounters {
	pick := func(onlyPhysical bool) map[string]netCounters {
		out := map[string]netCounters{}
		for _, iface := range all {
			if iface.Name == "lo" || (onlyPhysical && (physical == nil || !physical(iface.Name))) {
				continue
			}
			out[iface.Name] = netCounters{iface.BytesRecv, iface.BytesSent}
		}
		return out
	}
	if p := pick(true); len(p) > 0 {
		return p
	}
	return pick(false)
}

func counterDelta(previous, current uint64) uint64 {
	if current >= previous {
		return current - previous
	}
	return current
}

func addInto(sum *uint64, v uint64) bool {
	if v > math.MaxInt64-*sum {
		return false
	}
	*sum += v
	return true
}

func (c *collector) cpuPercent(ctx context.Context) *float64 {
	times, err := c.cpu(ctx, false)
	if err != nil || len(times) == 0 {
		c.havePrevious = false
		return nil
	}
	previous, ready := c.previous, c.havePrevious
	current := times[0]
	c.previous, c.havePrevious = current, true
	if !ready {
		return nil // A rate needs two observations.
	}
	// Linux includes guest time in User/Nice. Do not count it again.
	busy := func(t cpu.TimesStat) float64 {
		return t.User + t.Nice + t.System + t.Irq + t.Softirq + t.Steal
	}
	busyDelta := busy(current) - busy(previous)
	idleDelta := (current.Idle + current.Iowait) - (previous.Idle + previous.Iowait)
	total := busyDelta + idleDelta
	if busyDelta < 0 || idleDelta < 0 || total <= 0 || math.IsNaN(total) || math.IsInf(total, 0) {
		return nil
	}
	pct := 100 * (busyDelta / total)
	return &pct
}
