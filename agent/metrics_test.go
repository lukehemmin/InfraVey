//go:build linux

package main

import (
	"context"
	"errors"
	"testing"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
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
