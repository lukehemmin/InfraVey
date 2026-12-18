package ingest

import (
	"math"
	"testing"

	agentv1 "infra.local/infravey/proto/agentv1"
)

func TestValidSampleNetworkDelta(t *testing.T) {
	u := func(v uint64) *uint64 { return &v }
	m := func(v uint32) *uint32 { return &v }
	for _, c := range []struct {
		name string
		s    *agentv1.Sample
		want bool
	}{
		{"no delta", &agentv1.Sample{NetworkRxBytes: u(1)}, true},
		{"complete", &agentv1.Sample{NetworkRxDeltaBytes: u(10), NetworkTxDeltaBytes: u(0), NetworkDeltaMs: m(5000)}, true},
		{"missing interval", &agentv1.Sample{NetworkRxDeltaBytes: u(10), NetworkTxDeltaBytes: u(0)}, false},
		{"missing tx", &agentv1.Sample{NetworkRxDeltaBytes: u(10), NetworkDeltaMs: m(5000)}, false},
		{"zero interval", &agentv1.Sample{NetworkRxDeltaBytes: u(0), NetworkTxDeltaBytes: u(0), NetworkDeltaMs: m(0)}, false},
		{"interval over 60s", &agentv1.Sample{NetworkRxDeltaBytes: u(0), NetworkTxDeltaBytes: u(0), NetworkDeltaMs: m(60_001)}, false},
		{"1 Tbit/s", &agentv1.Sample{NetworkRxDeltaBytes: u(125_000_000 * 1000), NetworkTxDeltaBytes: u(0), NetworkDeltaMs: m(1000)}, true},
		{"faster than 1 Tbit/s", &agentv1.Sample{NetworkRxDeltaBytes: u(125_000_000*1000 + 1), NetworkTxDeltaBytes: u(0), NetworkDeltaMs: m(1000)}, false},
		{"above int64", &agentv1.Sample{NetworkRxDeltaBytes: u(math.MaxInt64 + 1), NetworkTxDeltaBytes: u(0), NetworkDeltaMs: m(60_000)}, false},
	} {
		if got := validSample(c.s); got != c.want {
			t.Errorf("%s: validSample = %v, want %v", c.name, got, c.want)
		}
	}
}
