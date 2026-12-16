package api

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type neverRunner struct{}

func (neverRunner) Run(context.Context, string, ...string) ([]byte, error) {
	return []byte("[]"), nil
}

func TestRequestsRequireMTLSAndBearer(t *testing.T) {
	handler := New(strings.Repeat("a", 48), neverRunner{}, slog.New(slog.NewTextHandler(io.Discard, nil))).Handler()
	request := httptest.NewRequest(http.MethodGet, "/v1/tunnels", nil)
	request.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 48))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("got status %d", response.Code)
	}
}

func TestAuthorizationRejectsIncorrectToken(t *testing.T) {
	handler := New(strings.Repeat("a", 48), neverRunner{}, slog.New(slog.NewTextHandler(io.Discard, nil))).Handler()
	request := httptest.NewRequest(http.MethodGet, "/v1/tunnels", nil)
	request.TLS = &tls.ConnectionState{
		PeerCertificates: []*x509.Certificate{{}},
		VerifiedChains:   [][]*x509.Certificate{{{}}},
	}
	request.Header.Set("Authorization", "Bearer "+strings.Repeat("b", 48))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("got status %d", response.Code)
	}
}
