package monitor

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/mhsnzar309-netizen/VPNSOPR-PANEL/agent/internal/network"
)

type Snapshot struct {
	Hostname             string  `json:"hostname"`
	OSRelease            string  `json:"os_release"`
	Architecture         string  `json:"architecture"`
	CPUCores             int     `json:"cpu_cores"`
	Load1                float64 `json:"load_1m"`
	Load5                float64 `json:"load_5m"`
	Load15               float64 `json:"load_15m"`
	MemoryTotalBytes     uint64  `json:"memory_total_bytes"`
	MemoryAvailableBytes uint64  `json:"memory_available_bytes"`
	DiskTotalBytes       uint64  `json:"disk_total_bytes"`
	DiskAvailableBytes   uint64  `json:"disk_available_bytes"`
	UptimeSeconds        float64 `json:"uptime_seconds"`
	TunnelCount          int     `json:"tunnel_count"`
	TunnelRXBytes        uint64  `json:"tunnel_rx_bytes"`
	TunnelTXBytes        uint64  `json:"tunnel_tx_bytes"`
}

func Collect(ctx context.Context, runner network.Runner) (Snapshot, error) {
	snapshot, _, err := CollectWithLinks(ctx, runner)
	return snapshot, err
}

func CollectWithLinks(ctx context.Context, runner network.Runner) (Snapshot, []network.Link, error) {
	snapshot := Snapshot{Architecture: runtime.GOARCH, CPUCores: runtime.NumCPU()}
	if hostname, err := os.Hostname(); err == nil {
		snapshot.Hostname = hostname
	}
	if release, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		snapshot.OSRelease = strings.TrimSpace(string(release))
	}
	if snapshot.OSRelease == "" {
		return Snapshot{}, nil, errors.New("cannot read kernel release")
	}
	if err := readLoad(&snapshot); err != nil {
		return Snapshot{}, nil, err
	}
	if err := readMemory(&snapshot); err != nil {
		return Snapshot{}, nil, err
	}
	if err := readDisk(&snapshot); err != nil {
		return Snapshot{}, nil, err
	}
	if err := readUptime(&snapshot); err != nil {
		return Snapshot{}, nil, err
	}
	links, err := network.List(ctx, runner)
	if err != nil {
		return Snapshot{}, nil, err
	}
	snapshot.TunnelCount = len(links)
	for _, link := range links {
		snapshot.TunnelRXBytes += link.RXBytes
		snapshot.TunnelTXBytes += link.TXBytes
	}
	return snapshot, links, nil
}

func readLoad(snapshot *Snapshot) error {
	contents, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return errors.New("cannot read CPU load")
	}
	fields := strings.Fields(string(contents))
	if len(fields) < 3 {
		return errors.New("invalid CPU load data")
	}
	values := []*float64{&snapshot.Load1, &snapshot.Load5, &snapshot.Load15}
	for index := range values {
		parsed, parseErr := strconv.ParseFloat(fields[index], 64)
		if parseErr != nil {
			return errors.New("invalid CPU load data")
		}
		*values[index] = parsed
	}
	return nil
}

func readMemory(snapshot *Snapshot) error {
	file, err := os.Open("/proc/meminfo")
	if err != nil {
		return errors.New("cannot read memory information")
	}
	defer file.Close()
	values := map[string]uint64{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		parts := strings.Fields(scanner.Text())
		if len(parts) < 2 {
			continue
		}
		if parts[0] != "MemTotal:" && parts[0] != "MemAvailable:" {
			continue
		}
		value, parseErr := strconv.ParseUint(parts[1], 10, 64)
		if parseErr == nil {
			values[strings.TrimSuffix(parts[0], ":")] = value * 1024
		}
	}
	if err := scanner.Err(); err != nil {
		return errors.New("cannot parse memory information")
	}
	if values["MemTotal"] == 0 {
		return errors.New("memory total is unavailable")
	}
	snapshot.MemoryTotalBytes = values["MemTotal"]
	snapshot.MemoryAvailableBytes = values["MemAvailable"]
	return nil
}

func readDisk(snapshot *Snapshot) error {
	var stat syscall.Statfs_t
	if err := syscall.Statfs("/", &stat); err != nil {
		return errors.New("cannot read disk information")
	}
	snapshot.DiskTotalBytes = stat.Blocks * uint64(stat.Bsize)
	snapshot.DiskAvailableBytes = stat.Bavail * uint64(stat.Bsize)
	return nil
}

func readUptime(snapshot *Snapshot) error {
	contents, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return errors.New("cannot read system uptime")
	}
	fields := strings.Fields(string(contents))
	if len(fields) == 0 {
		return errors.New("invalid system uptime data")
	}
	value, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return errors.New("invalid system uptime data")
	}
	snapshot.UptimeSeconds = value
	return nil
}

func Prometheus(snapshot Snapshot, links []network.Link) string {
	var out strings.Builder
	writeMetric := func(name, help string, value any) {
		fmt.Fprintf(&out, "# HELP %s %s\n# TYPE %s gauge\n%s %v\n", name, help, name, name, value)
	}
	writeMetric("vpnsopr_node_cpu_cores", "Logical CPU cores visible to the agent.", snapshot.CPUCores)
	writeMetric("vpnsopr_node_load_1m", "System load average over one minute.", snapshot.Load1)
	writeMetric("vpnsopr_node_load_5m", "System load average over five minutes.", snapshot.Load5)
	writeMetric("vpnsopr_node_load_15m", "System load average over fifteen minutes.", snapshot.Load15)
	writeMetric("vpnsopr_node_memory_total_bytes", "Total system memory in bytes.", snapshot.MemoryTotalBytes)
	writeMetric("vpnsopr_node_memory_available_bytes", "Available system memory in bytes.", snapshot.MemoryAvailableBytes)
	writeMetric("vpnsopr_node_disk_total_bytes", "Root filesystem size in bytes.", snapshot.DiskTotalBytes)
	writeMetric("vpnsopr_node_disk_available_bytes", "Available bytes on the root filesystem.", snapshot.DiskAvailableBytes)
	writeMetric("vpnsopr_node_uptime_seconds", "System uptime in seconds.", snapshot.UptimeSeconds)
	writeMetric("vpnsopr_node_tunnel_count", "Number of recognized kernel tunnel interfaces.", snapshot.TunnelCount)
	writeMetric("vpnsopr_node_tunnel_rx_bytes_total", "Bytes received across recognized tunnel interfaces.", snapshot.TunnelRXBytes)
	writeMetric("vpnsopr_node_tunnel_tx_bytes_total", "Bytes transmitted across recognized tunnel interfaces.", snapshot.TunnelTXBytes)
	for _, link := range links {
		fmt.Fprintf(&out, "vpnsopr_tunnel_rx_bytes_total{name=%q,type=%q} %d\n", link.Name, link.Type, link.RXBytes)
		fmt.Fprintf(&out, "vpnsopr_tunnel_tx_bytes_total{name=%q,type=%q} %d\n", link.Name, link.Type, link.TXBytes)
	}
	return out.String()
}
