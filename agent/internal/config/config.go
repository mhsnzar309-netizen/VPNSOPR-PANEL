package config

import (
	"fmt"
	"os"
	"strings"
)

type Config struct {
	ListenAddr     string
	BearerToken    string
	TLSCert        string
	TLSKey         string
	MasterClientCA string
}

func FromEnv() (Config, error) {
	cfg := Config{
		ListenAddr:     env("VPNSOPR_LISTEN_ADDR", "127.0.0.1:9443"),
		BearerToken:    os.Getenv("VPNSOPR_AGENT_TOKEN"),
		TLSCert:        os.Getenv("VPNSOPR_TLS_CERT"),
		TLSKey:         os.Getenv("VPNSOPR_TLS_KEY"),
		MasterClientCA: os.Getenv("VPNSOPR_MASTER_CLIENT_CA"),
	}
	missing := make([]string, 0, 4)
	for key, value := range map[string]string{
		"VPNSOPR_AGENT_TOKEN":      cfg.BearerToken,
		"VPNSOPR_TLS_CERT":         cfg.TLSCert,
		"VPNSOPR_TLS_KEY":          cfg.TLSKey,
		"VPNSOPR_MASTER_CLIENT_CA": cfg.MasterClientCA,
	} {
		if strings.TrimSpace(value) == "" {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("required environment variables are missing: %s", strings.Join(missing, ", "))
	}
	if len(cfg.BearerToken) < 32 {
		return Config{}, fmt.Errorf("VPNSOPR_AGENT_TOKEN must contain at least 32 characters")
	}
	return cfg, nil
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
