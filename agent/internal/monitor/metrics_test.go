package monitor

import (
	"context"
	"strings"
	"testing"

	"github.com/mhsnzar309-netizen/VPNSOPR-PANEL/agent/internal/network"
)

type emptyLinkRunner struct{}

func (emptyLinkRunner) Run(context.Context, string, ...string) ([]byte, error) {
	return []byte("[]"), nil
}

func TestCollectReadsLiveLinuxResourceMetrics(t *testing.T) {
	snapshot, links, err := CollectWithLinks(context.Background(), emptyLinkRunner{})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.CPUCores < 1 || snapshot.MemoryTotalBytes == 0 || snapshot.DiskTotalBytes == 0 || snapshot.UptimeSeconds <= 0 {
		t.Fatalf("incomplete live metrics: %+v", snapshot)
	}
	if len(links) != 0 || snapshot.TunnelCount != 0 {
		t.Fatalf("expected no tunnels from empty iproute2 response: %+v, %+v", snapshot, links)
	}
	if !strings.Contains(Prometheus(snapshot, []network.Link{}), "vpnsopr_node_memory_total_bytes") {
		t.Fatal("Prometheus exposition is missing memory metrics")
	}
}
