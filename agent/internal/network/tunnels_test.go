package network

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

type recordingRunner struct {
	calls [][]string
}

func (r *recordingRunner) Run(_ context.Context, binary string, args ...string) ([]byte, error) {
	call := append([]string{binary}, args...)
	r.calls = append(r.calls, call)
	if reflect.DeepEqual(call, []string{"ip", "-json", "-s", "-details", "link", "show"}) {
		return []byte("[]"), nil
	}
	if reflect.DeepEqual(call, []string{"ip", "link", "set", "dev", "gre0", "mtu", "1400"}) {
		return nil, errors.New("simulated iproute2 failure")
	}
	return nil, nil
}

func TestCreateArgsGREUsesArgumentArray(t *testing.T) {
	tunnel := Tunnel{Type: "gre", Name: "gre-edge1", Local: "192.0.2.10", Remote: "198.51.100.20", MTU: 1400, Addresses: []string{"10.20.0.1/30"}}
	commands, err := CreateArgs(tunnel)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"tunnel", "add", "gre-edge1", "mode", "gre", "local", "192.0.2.10", "remote", "198.51.100.20"},
		{"address", "add", "10.20.0.1/30", "dev", "gre-edge1"},
		{"link", "set", "dev", "gre-edge1", "mtu", "1400"},
		{"link", "set", "dev", "gre-edge1", "up"},
	}
	if !reflect.DeepEqual(commands, want) {
		t.Fatalf("commands = %#v, want %#v", commands, want)
	}
}

func TestCreateArgsVXLANIncludesStaticFDB(t *testing.T) {
	commands, err := CreateArgs(Tunnel{Type: "vxlan", Name: "vxlan01", Local: "192.0.2.10", Remote: "198.51.100.20", VNI: 42, MTU: 1400})
	if err != nil {
		t.Fatal(err)
	}
	if commands[1][0] != "fdb" || commands[1][5] != "dst" || commands[1][6] != "198.51.100.20" {
		t.Fatalf("missing static VXLAN FDB command: %#v", commands)
	}
}

func TestValidationRejectsCommandInjectionInInterfaceName(t *testing.T) {
	bad := Tunnel{Type: "gre", Name: "gre0;reboot", Local: "192.0.2.1", Remote: "198.51.100.1", MTU: 1400}
	if err := Validate(bad); err == nil {
		t.Fatal("expected invalid interface name")
	}
}

func TestValidationRequiresVNIForVXLAN(t *testing.T) {
	bad := Tunnel{Type: "vxlan", Name: "vxlan0", Local: "192.0.2.1", Remote: "198.51.100.1", MTU: 1400}
	if err := Validate(bad); err == nil {
		t.Fatal("expected missing VNI error")
	}
}

func TestValidationRejectsMixedEndpointFamilies(t *testing.T) {
	bad := Tunnel{Type: "gre", Name: "gre0", Local: "192.0.2.1", Remote: "2001:db8::1", MTU: 1400}
	if err := Validate(bad); err == nil {
		t.Fatal("expected endpoint family error")
	}
}

func TestCreateRollsBackWhenKernelConfigurationFails(t *testing.T) {
	runner := &recordingRunner{}
	tunnel := Tunnel{Type: "gre", Name: "gre0", Local: "192.0.2.1", Remote: "198.51.100.1", MTU: 1400}
	if _, err := Create(context.Background(), runner, tunnel); err == nil {
		t.Fatal("expected create failure")
	}
	wantRollback := []string{"ip", "link", "delete", "dev", "gre0"}
	if !reflect.DeepEqual(runner.calls[len(runner.calls)-1], wantRollback) {
		t.Fatalf("last command = %#v, want rollback %#v", runner.calls[len(runner.calls)-1], wantRollback)
	}
}

func TestWireGuardConfigurationNeverPassesPrivateKeyAsArgument(t *testing.T) {
	privateKey := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
	publicKey := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("p", 32)))
	runner := &recordingRunner{}
	tunnel := Tunnel{
		Type: "wireguard", Name: "wg-edge1", PrivateKey: privateKey, ListenPort: 51820,
		Peers: []WGPeer{{PublicKey: publicKey, Endpoint: "198.51.100.20:51820", AllowedIPs: []string{"10.20.0.2/32"}, PersistentKeepalive: 25}},
	}
	if err := configureWireGuard(context.Background(), runner, tunnel); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 2 {
		t.Fatalf("got %d wg calls, want key plus peer", len(runner.calls))
	}
	if strings.Contains(strings.Join(runner.calls[0], " "), privateKey) {
		t.Fatal("private key was passed on the command line")
	}
	keyPath := runner.calls[0][4]
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
		t.Fatalf("temporary key file should be removed, stat error = %v", err)
	}
}

func TestWireGuardRequiresAValidPrivateKeyAndPeer(t *testing.T) {
	bad := Tunnel{Type: "wireguard", Name: "wg0", PrivateKey: "not-a-key", MTU: 1420}
	if err := Validate(bad); err == nil {
		t.Fatal("expected invalid WireGuard configuration error")
	}
}

func TestRouteArgsUseDedicatedRoutingTable(t *testing.T) {
	command, args, err := RouteArgs(Route{Destination: "10.20.0.1/24", Gateway: "192.0.2.1", Device: "wg-edge1", Table: 100, Metric: 25}, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"route", "add", "10.20.0.0/24", "via", "192.0.2.1", "dev", "wg-edge1", "table", "100", "metric", "25"}
	if command != "ip" || !reflect.DeepEqual(args, want) {
		t.Fatalf("got %s %#v, want ip %#v", command, args, want)
	}
}

func TestRouteValidationRejectsDefaultAndReservedTables(t *testing.T) {
	base := Route{Destination: "0.0.0.0/0", Device: "eth0", Table: 100, Metric: 100}
	if _, err := ValidateRoute(base); err == nil {
		t.Fatal("expected default route rejection")
	}
	base.Destination = "10.0.0.0/8"
	base.Table = 254
	if _, err := ValidateRoute(base); err == nil {
		t.Fatal("expected reserved table rejection")
	}
}

func TestPointToPointPeer(t *testing.T) {
	for input, want := range map[string]string{"10.9.0.1/30": "10.9.0.2", "10.0.0.3/31": "10.0.0.2", "10.0.0.1/24": "", "192.0.2.1/30": "", "10.0.0.0/30": ""} {
		if Peer(input) != want {
			t.Fatal(input)
		}
	}
}
