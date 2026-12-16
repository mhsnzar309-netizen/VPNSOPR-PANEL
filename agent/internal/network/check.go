package network

import (
	"context"
	"errors"
	"net"
	"time"
)

// For a two-host IPv4 link derive the only other usable address locally.
func Peer(addr string) string {
	ip, prefix, err := net.ParseCIDR(addr)
	if err != nil || ip.To4() == nil || !ip.IsPrivate() {
		return ""
	}
	v := ip.To4()
	bits, _ := prefix.Mask.Size()
	switch bits {
	case 31:
		v[3] ^= 1
	case 30:
		if v[3]%4 != 1 && v[3]%4 != 2 {
			return ""
		}
		v[3] ^= 3
	default:
		return ""
	}
	return v.String()
}

func Check(ctx context.Context, runner Runner, name string) (map[string]any, error) {
	if !ifnamePattern.MatchString(name) {
		return nil, errors.New("invalid interface")
	}
	read := func() (Link, error) {
		links, err := List(ctx, runner)
		if err != nil {
			return Link{}, err
		}
		for _, l := range links {
			if l.Name == name {
				return l, nil
			}
		}
		return Link{}, errors.New("missing tunnel")
	}
	a, err := read()
	if err != nil {
		return nil, err
	}
	start := time.Now()
	result := map[string]any{"state": a.State, "peer_status": "unsupported"}
	dev, err := net.InterfaceByName(name)
	if err != nil {
		return nil, err
	}
	addrs, err := dev.Addrs()
	if err != nil {
		return nil, err
	}
	for _, addr := range addrs {
		peer := Peer(addr.String())
		if peer == "" {
			continue
		}
		result["peer"] = peer
		_, err = runner.Run(ctx, "ping", "-n", "-I", name, "-c", "3", "-W", "1", "-w", "4", peer)
		result["peer_status"] = "unconfirmed"
		if err == nil {
			result["peer_status"] = "reachable"
		}
		break
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(2 * time.Second):
	}
	b, err := read()
	if err != nil || b.RXBytes < a.RXBytes || b.TXBytes < a.TXBytes {
		return nil, errors.New("counters unavailable")
	}
	elapsed := time.Since(start).Seconds()
	result["rx_mbps"] = float64(b.RXBytes-a.RXBytes) * 8 / elapsed / 1e6
	result["tx_mbps"] = float64(b.TXBytes-a.TXBytes) * 8 / elapsed / 1e6
	return result, nil
}
