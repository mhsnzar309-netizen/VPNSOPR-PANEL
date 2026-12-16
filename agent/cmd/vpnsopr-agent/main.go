package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/mhsnzar309-netizen/VPNSOPR-PANEL/agent/internal/api"
	"github.com/mhsnzar309-netizen/VPNSOPR-PANEL/agent/internal/config"
	"github.com/mhsnzar309-netizen/VPNSOPR-PANEL/agent/internal/network"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.FromEnv()
	if err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(2)
	}
	caPEM, err := os.ReadFile(cfg.MasterClientCA)
	if err != nil {
		logger.Error("cannot read Master client CA", "error", err)
		os.Exit(2)
	}
	clientCAs := x509.NewCertPool()
	if ok := clientCAs.AppendCertsFromPEM(caPEM); !ok {
		logger.Error("Master client CA file contains no valid certificates")
		os.Exit(2)
	}

	handler := api.New(cfg.BearerToken, network.OSRunner{}, logger).Handler()
	server := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 16,
		TLSConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			ClientAuth: tls.RequireAndVerifyClientCert,
			ClientCAs:  clientCAs,
		},
	}
	logger.Info("VPNSOPR Node Agent listening", "address", cfg.ListenAddr)
	if err := server.ListenAndServeTLS(cfg.TLSCert, cfg.TLSKey); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("Agent stopped", "error", err)
		os.Exit(1)
	}
}
