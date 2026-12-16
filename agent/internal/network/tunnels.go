package network

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var ifnamePattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,14}$`)
var operationMu sync.Mutex

type Tunnel struct {
	Type       string   `json:"type"`
	Name       string   `json:"name"`
	Local      string   `json:"local,omitempty"`
	Remote     string   `json:"remote,omitempty"`
	MTU        int      `json:"mtu"`
	Addresses  []string `json:"addresses,omitempty"`
	VNI        int      `json:"vni,omitempty"`
	IfID       uint32   `json:"if_id,omitempty"`
	Underlay   string   `json:"underlay,omitempty"`
	PrivateKey string   `json:"private_key,omitempty"`
	ListenPort int      `json:"listen_port,omitempty"`
	Peers      []WGPeer `json:"peers,omitempty"`
}

type WGPeer struct {
	PublicKey           string   `json:"public_key"`
	Endpoint            string   `json:"endpoint,omitempty"`
	AllowedIPs          []string `json:"allowed_ips"`
	PersistentKeepalive int      `json:"persistent_keepalive,omitempty"`
}

type Link struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	MTU     int      `json:"mtu"`
	State   string   `json:"state,omitempty"`
	Flags   []string `json:"flags,omitempty"`
	RXBytes uint64   `json:"rx_bytes"`
	TXBytes uint64   `json:"tx_bytes"`
}

type rawLink struct {
	IfName    string   `json:"ifname"`
	MTU       int      `json:"mtu"`
	OperState string   `json:"operstate"`
	Flags     []string `json:"flags"`
	LinkInfo  struct {
		InfoKind string `json:"info_kind"`
	} `json:"linkinfo"`
	Stats64 *linkStats `json:"stats64"`
	Stats   *linkStats `json:"stats"`
}

type linkStats struct {
	RX struct {
		Bytes uint64 `json:"bytes"`
	} `json:"rx"`
	TX struct {
		Bytes uint64 `json:"bytes"`
	} `json:"tx"`
}

var tunnelKinds = map[string]bool{
	"wireguard": true, "gre": true, "ipip": true, "sit": true,
	"vxlan": true, "gretap": true, "xfrm": true, "ip6gre": true, "ip6gretap": true,
}

func Validate(t Tunnel) error {
	if !ifnamePattern.MatchString(t.Name) {
		return errors.New("invalid Linux interface name")
	}
	if t.MTU < 576 || t.MTU > 9000 {
		return errors.New("MTU must be between 576 and 9000")
	}
	if t.Type != "wireguard" && t.Type != "gre" && t.Type != "ipip" && t.Type != "sit" && t.Type != "vxlan" && t.Type != "gretap" && t.Type != "xfrm" {
		return errors.New("unsupported tunnel type")
	}
	if t.Type == "gre" || t.Type == "ipip" || t.Type == "sit" || t.Type == "gretap" {
		local, err := netipParse(t.Local)
		if err != nil {
			return errors.New("local must be an IP address")
		}
		remote, err := netipParse(t.Remote)
		if err != nil {
			return errors.New("remote must be an IP address")
		}
		if (local.To4() != nil) != (remote.To4() != nil) {
			return errors.New("local and remote address families must match")
		}
		if (t.Type == "ipip" || t.Type == "sit" || t.Type == "gretap") && local.To4() == nil {
			return fmt.Errorf("%s endpoints must be IPv4 in this release", t.Type)
		}
	}
	if t.Type == "vxlan" {
		if t.VNI < 1 || t.VNI > 16777215 {
			return errors.New("vxlan requires a valid VNI")
		}
		local, err := netipParse(t.Local)
		if err != nil || local.To4() == nil {
			return errors.New("vxlan local endpoint must be IPv4")
		}
		remote, err := netipParse(t.Remote)
		if err != nil || remote.To4() == nil {
			return errors.New("vxlan remote endpoint must be IPv4")
		}
	}
	if t.Type == "xfrm" {
		if t.IfID == 0 || !ifnamePattern.MatchString(t.Underlay) {
			return errors.New("xfrm requires if_id and a valid underlay interface")
		}
	}
	if t.Type == "wireguard" {
		if t.PrivateKey == "" || len(t.Peers) == 0 {
			return errors.New("wireguard requires a private key and at least one peer")
		}
		privateKey, err := base64.StdEncoding.DecodeString(t.PrivateKey)
		if err != nil || len(privateKey) != 32 {
			return errors.New("wireguard private key must be a base64 32-byte key")
		}
		if t.ListenPort < 0 || t.ListenPort > 65535 {
			return errors.New("wireguard listen_port is invalid")
		}
		for _, peer := range t.Peers {
			publicKey, err := base64.StdEncoding.DecodeString(peer.PublicKey)
			if err != nil || len(publicKey) != 32 {
				return errors.New("wireguard peer public key must be a base64 32-byte key")
			}
			if len(peer.AllowedIPs) == 0 || len(peer.AllowedIPs) > 64 {
				return errors.New("wireguard peer requires 1 to 64 allowed IP prefixes")
			}
			for _, allowedIP := range peer.AllowedIPs {
				if _, _, err := net.ParseCIDR(allowedIP); err != nil {
					return errors.New("wireguard allowed_ips must be valid prefixes")
				}
			}
			if peer.PersistentKeepalive < 0 || peer.PersistentKeepalive > 65535 {
				return errors.New("wireguard persistent_keepalive is invalid")
			}
			if peer.Endpoint != "" {
				host, port, err := net.SplitHostPort(peer.Endpoint)
				parsedPort, portErr := strconv.Atoi(port)
				if err != nil || portErr != nil || net.ParseIP(host) == nil || parsedPort < 1 || parsedPort > 65535 {
					return errors.New("wireguard endpoint must be an IP literal and UDP port")
				}
			}
		}
	} else if t.PrivateKey != "" || t.ListenPort != 0 || len(t.Peers) > 0 {
		return errors.New("private_key, listen_port, and peers are only valid for wireguard")
	}
	if t.Type != "vxlan" && t.VNI != 0 {
		return errors.New("vni is only valid for vxlan")
	}
	if t.Type != "xfrm" && (t.IfID != 0 || t.Underlay != "") {
		return errors.New("if_id and underlay are only valid for xfrm")
	}
	seen := map[string]bool{}
	for _, address := range t.Addresses {
		ip, _, err := net.ParseCIDR(address)
		if err != nil || ip == nil {
			return errors.New("addresses must be valid IP prefixes")
		}
		if seen[address] {
			return errors.New("addresses must be unique")
		}
		seen[address] = true
	}
	if len(t.Addresses) > 16 {
		return errors.New("at most 16 addresses may be attached")
	}
	return nil
}

// Parse IP literals without accepting zones, hostnames, or CIDR suffixes.
func netipParse(value string) (net.IP, error) {
	ip := net.ParseIP(value)
	if ip == nil || strings.Contains(value, "%") {
		return nil, errors.New("invalid IP")
	}
	return ip, nil
}

func CreateArgs(t Tunnel) ([][]string, error) {
	if err := Validate(t); err != nil {
		return nil, err
	}
	var commands [][]string
	switch t.Type {
	case "wireguard":
		commands = append(commands, []string{"link", "add", "dev", t.Name, "type", "wireguard"})
	case "gre":
		if net.ParseIP(t.Local).To4() != nil {
			commands = append(commands, []string{"tunnel", "add", t.Name, "mode", "gre", "local", t.Local, "remote", t.Remote})
		} else {
			commands = append(commands, []string{"-6", "tunnel", "add", t.Name, "mode", "ip6gre", "local", t.Local, "remote", t.Remote})
		}
	case "ipip", "sit":
		commands = append(commands, []string{"tunnel", "add", t.Name, "mode", t.Type, "local", t.Local, "remote", t.Remote})
	case "gretap":
		commands = append(commands, []string{"link", "add", t.Name, "type", "gretap", "local", t.Local, "remote", t.Remote})
	case "vxlan":
		commands = append(commands,
			[]string{"link", "add", t.Name, "type", "vxlan", "id", strconv.Itoa(t.VNI), "local", t.Local, "dstport", "4789"},
			[]string{"fdb", "append", "00:00:00:00:00:00", "dev", t.Name, "dst", t.Remote, "self", "permanent"})
	case "xfrm":
		commands = append(commands, []string{"link", "add", t.Name, "type", "xfrm", "if_id", strconv.FormatUint(uint64(t.IfID), 10), "dev", t.Underlay})
	}
	for _, address := range t.Addresses {
		ip, _, _ := net.ParseCIDR(address)
		family := []string{}
		if ip.To4() == nil {
			family = append(family, "-6")
		}
		commands = append(commands, append(family, "address", "add", address, "dev", t.Name))
	}
	commands = append(commands, []string{"link", "set", "dev", t.Name, "mtu", strconv.Itoa(t.MTU)})
	commands = append(commands, []string{"link", "set", "dev", t.Name, "up"})
	return commands, nil
}

func configureWireGuard(ctx context.Context, runner Runner, tunnel Tunnel) error {
	keyFile, err := os.CreateTemp("", "vpnsopr-wg-key-*")
	if err != nil {
		return errors.New("cannot prepare WireGuard key file")
	}
	path := keyFile.Name()
	defer wipeAndRemove(path)
	if err := keyFile.Chmod(0600); err != nil {
		_ = keyFile.Close()
		return errors.New("cannot secure WireGuard key file")
	}
	if _, err := keyFile.WriteString(tunnel.PrivateKey); err != nil {
		_ = keyFile.Close()
		return errors.New("cannot write WireGuard key file")
	}
	if err := keyFile.Sync(); err != nil {
		_ = keyFile.Close()
		return errors.New("cannot sync WireGuard key file")
	}
	if err := keyFile.Close(); err != nil {
		return errors.New("cannot close WireGuard key file")
	}

	args := []string{"set", tunnel.Name, "private-key", path}
	if tunnel.ListenPort > 0 {
		args = append(args, "listen-port", strconv.Itoa(tunnel.ListenPort))
	}
	if _, err := runner.Run(ctx, "wg", args...); err != nil {
		return errors.New("cannot configure WireGuard interface")
	}
	for _, peer := range tunnel.Peers {
		peerArgs := []string{"set", tunnel.Name, "peer", peer.PublicKey, "allowed-ips", strings.Join(peer.AllowedIPs, ",")}
		if peer.Endpoint != "" {
			peerArgs = append(peerArgs, "endpoint", peer.Endpoint)
		}
		if peer.PersistentKeepalive > 0 {
			peerArgs = append(peerArgs, "persistent-keepalive", strconv.Itoa(peer.PersistentKeepalive))
		}
		if _, err := runner.Run(ctx, "wg", peerArgs...); err != nil {
			return errors.New("cannot configure WireGuard peer")
		}
	}
	return nil
}

func wipeAndRemove(path string) {
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err == nil {
		if info, statErr := file.Stat(); statErr == nil && info.Size() > 0 {
			_, _ = file.Write(make([]byte, info.Size()))
			_ = file.Sync()
		}
		_ = file.Close()
	}
	_ = os.Remove(path)
}

func readRawLinks(ctx context.Context, runner Runner) ([]rawLink, error) {
	output, err := runner.Run(ctx, "ip", "-json", "-s", "-details", "link", "show")
	if err != nil {
		return nil, errors.New("cannot read network links")
	}
	var raw []rawLink
	if err := json.Unmarshal(output, &raw); err != nil {
		return nil, errors.New("iproute2 returned invalid JSON")
	}
	return raw, nil
}

func List(ctx context.Context, runner Runner) ([]Link, error) {
	raw, err := readRawLinks(ctx, runner)
	if err != nil {
		return nil, err
	}
	links := make([]Link, 0)
	for _, link := range raw {
		kind := link.LinkInfo.InfoKind
		if !tunnelKinds[kind] {
			continue
		}
		entry := Link{Name: link.IfName, Type: kind, MTU: link.MTU, State: link.OperState, Flags: link.Flags}
		stats := link.Stats64
		if stats == nil {
			stats = link.Stats
		}
		if stats != nil {
			entry.RXBytes, entry.TXBytes = stats.RX.Bytes, stats.TX.Bytes
		}
		links = append(links, entry)
	}
	return links, nil
}

func Create(ctx context.Context, runner Runner, t Tunnel) (Link, error) {
	operationMu.Lock()
	defer operationMu.Unlock()
	commands, err := CreateArgs(t)
	if err != nil {
		return Link{}, err
	}
	raw, err := readRawLinks(ctx, runner)
	if err != nil {
		return Link{}, err
	}
	for _, link := range raw {
		if link.IfName == t.Name {
			return Link{}, errors.New("interface already exists")
		}
	}
	for i, args := range commands {
		binary := "ip"
		if t.Type == "vxlan" && i == 1 {
			binary = "bridge"
		}
		if _, err := runner.Run(ctx, binary, args...); err != nil {
			if i > 0 {
				_, _ = runner.Run(context.WithoutCancel(ctx), "ip", "link", "delete", "dev", t.Name)
			}
			return Link{}, fmt.Errorf("tunnel configuration failed at step %d", i+1)
		}
		if t.Type == "wireguard" && i == 0 {
			if err := configureWireGuard(ctx, runner, t); err != nil {
				_, _ = runner.Run(ctx, "ip", "link", "delete", "dev", t.Name)
				return Link{}, errors.New("tunnel configuration failed")
			}
		}
	}
	links, err := List(ctx, runner)
	if err != nil {
		_, _ = runner.Run(ctx, "ip", "link", "delete", "dev", t.Name)
		return Link{}, err
	}
	for _, link := range links {
		if link.Name == t.Name {
			return link, nil
		}
	}
	_, _ = runner.Run(ctx, "ip", "link", "delete", "dev", t.Name)
	return Link{}, errors.New("created interface was not reported by iproute2")
}

func Delete(ctx context.Context, runner Runner, name string) error {
	operationMu.Lock()
	defer operationMu.Unlock()
	if !ifnamePattern.MatchString(name) {
		return errors.New("invalid Linux interface name")
	}
	links, err := List(ctx, runner)
	if err != nil {
		return err
	}
	for _, link := range links {
		if link.Name == name {
			if _, err := runner.Run(ctx, "ip", "link", "delete", "dev", name); err != nil {
				return errors.New("cannot delete tunnel interface")
			}
			return nil
		}
	}
	return errors.New("tunnel not found")
}
