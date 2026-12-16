package network

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

// Route describes a unicast route in a non-reserved routing table. The API
// intentionally excludes default routes and the main/local tables.
type Route struct {
	Destination string `json:"destination"`
	Gateway     string `json:"gateway,omitempty"`
	Device      string `json:"device"`
	Table       int    `json:"table"`
	Metric      int    `json:"metric"`
}

type rawRoute struct {
	Destination string          `json:"dst"`
	Gateway     string          `json:"gateway"`
	Device      string          `json:"dev"`
	Table       json.RawMessage `json:"table"`
	Metric      int             `json:"metric"`
	Type        string          `json:"type"`
}

func ValidateRoute(route Route) (Route, error) {
	_, network, err := net.ParseCIDR(route.Destination)
	if err != nil {
		return Route{}, errors.New("destination must be an IP prefix")
	}
	oneBits, _ := network.Mask.Size()
	if oneBits == 0 {
		return Route{}, errors.New("default routes are not supported by the safe routing API")
	}
	route.Destination = network.String()
	if !ifnamePattern.MatchString(route.Device) {
		return Route{}, errors.New("route requires a valid output interface")
	}
	if route.Table < 1 || route.Table > 252 {
		return Route{}, errors.New("route table must be a dedicated table from 1 to 252")
	}
	if route.Metric < 1 || route.Metric > 4294967295 {
		return Route{}, errors.New("route metric is out of range")
	}
	if route.Gateway != "" {
		gateway := net.ParseIP(route.Gateway)
		if gateway == nil {
			return Route{}, errors.New("gateway must be an IP address")
		}
		if (network.IP.To4() != nil) != (gateway.To4() != nil) {
			return Route{}, errors.New("gateway and destination address families must match")
		}
	}
	return route, nil
}

func RouteArgs(route Route, remove bool) (string, []string, error) {
	validated, err := ValidateRoute(route)
	if err != nil {
		return "", nil, err
	}
	family := []string{}
	_, network, _ := net.ParseCIDR(validated.Destination)
	if network.IP.To4() == nil {
		family = append(family, "-6")
	}
	verb := "add"
	if remove {
		verb = "del"
	}
	args := append(family, "route", verb, validated.Destination)
	if validated.Gateway != "" {
		args = append(args, "via", validated.Gateway)
	}
	args = append(args, "dev", validated.Device, "table", strconv.Itoa(validated.Table), "metric", strconv.Itoa(validated.Metric))
	return "ip", args, nil
}

func ListRoutes(ctx context.Context, runner Runner) ([]Route, error) {
	routes := make([]Route, 0)
	for _, family := range [][]string{{}, {"-6"}} {
		args := append(append([]string{}, family...), "-json", "route", "show", "table", "all")
		output, err := runner.Run(ctx, "ip", args...)
		if err != nil {
			return nil, errors.New("cannot read routes")
		}
		var raw []rawRoute
		if err := json.Unmarshal(output, &raw); err != nil {
			return nil, errors.New("iproute2 returned invalid route JSON")
		}
		for _, entry := range raw {
			table := parseTableID(entry.Table)
			if table < 1 || table > 252 || entry.Destination == "default" || entry.Destination == "" || entry.Type != "" && entry.Type != "unicast" {
				continue
			}
			metric := entry.Metric
			if metric == 0 {
				metric = 100
			}
			routes = append(routes, Route{
				Destination: entry.Destination,
				Gateway:     entry.Gateway,
				Device:      entry.Device,
				Table:       table,
				Metric:      metric,
			})
		}
	}
	return routes, nil
}

func parseTableID(value json.RawMessage) int {
	if len(value) == 0 {
		return 254 // iproute2 omits table for the main table; never expose it as managed.
	}
	var numeric int
	if err := json.Unmarshal(value, &numeric); err == nil {
		return numeric
	}
	var label string
	if err := json.Unmarshal(value, &label); err != nil {
		return 254
	}
	if numeric, err := strconv.Atoi(label); err == nil {
		return numeric
	}
	switch strings.ToLower(label) {
	case "local":
		return 255
	case "main":
		return 254
	case "default":
		return 253
	default:
		return 254
	}
}

func CreateRoute(ctx context.Context, runner Runner, route Route) (Route, error) {
	operationMu.Lock()
	defer operationMu.Unlock()
	route, err := ValidateRoute(route)
	if err != nil {
		return Route{}, err
	}
	if _, err := runner.Run(ctx, "ip", "-json", "link", "show", "dev", route.Device); err != nil {
		return Route{}, errors.New("route output interface does not exist")
	}
	existing, err := ListRoutes(ctx, runner)
	if err != nil {
		return Route{}, err
	}
	for _, candidate := range existing {
		if candidate == route {
			return Route{}, errors.New("managed route already exists")
		}
	}
	binary, args, err := RouteArgs(route, false)
	if err != nil {
		return Route{}, err
	}
	if _, err := runner.Run(ctx, binary, args...); err != nil {
		return Route{}, errors.New("route add failed")
	}
	return route, nil
}

func DeleteRoute(ctx context.Context, runner Runner, route Route) error {
	operationMu.Lock()
	defer operationMu.Unlock()
	route, err := ValidateRoute(route)
	if err != nil {
		return err
	}
	current, err := ListRoutes(ctx, runner)
	if err != nil {
		return err
	}
	found := false
	for _, candidate := range current {
		if candidate == route {
			found = true
			break
		}
	}
	if !found {
		return errors.New("managed route not found")
	}
	binary, args, err := RouteArgs(route, true)
	if err != nil {
		return err
	}
	if _, err := runner.Run(ctx, binary, args...); err != nil {
		return fmt.Errorf("route delete failed")
	}
	return nil
}
