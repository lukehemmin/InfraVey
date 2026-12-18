//go:build linux

package main

import (
	"context"
	"math"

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

	previous     cpu.TimesStat
	havePrevious bool
}

func newCollector() *collector {
	return &collector{cpu: cpu.TimesWithContext, mem: mem.VirtualMemoryWithContext,
		disk: disk.UsageWithContext, net: net.IOCountersWithContext}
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
	if v, err := c.net(ctx, true); err == nil && len(v) > 0 {
		var rx, tx uint64
		for _, iface := range v {
			if iface.Name == "lo" {
				continue
			}
			if iface.BytesRecv > math.MaxUint64-rx || iface.BytesSent > math.MaxUint64-tx {
				return s
			}
			rx += iface.BytesRecv
			tx += iface.BytesSent
		}
		s.NetworkRxBytes, s.NetworkTxBytes = &rx, &tx
	}
	return s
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
