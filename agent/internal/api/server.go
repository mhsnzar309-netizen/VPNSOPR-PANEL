package api

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/mhsnzar309-netizen/VPNSOPR-PANEL/agent/internal/monitor"
	"github.com/mhsnzar309-netizen/VPNSOPR-PANEL/agent/internal/network"
)

type Server struct {
	token  string
	runner network.Runner
	logger *slog.Logger
}

func New(token string, runner network.Runner, logger *slog.Logger) *Server {
	return &Server{token: token, runner: runner, logger: logger}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /healthz", s.auth(http.HandlerFunc(s.health)))
	mux.Handle("GET /v1/tunnels", s.auth(http.HandlerFunc(s.listTunnels)))
	mux.Handle("POST /v1/tunnels/{name}/check", s.auth(http.HandlerFunc(s.checkLink)))
	mux.Handle("POST /v1/tunnels", s.auth(http.HandlerFunc(s.createTunnel)))
	mux.Handle("DELETE /v1/tunnels/{name}", s.auth(http.HandlerFunc(s.deleteTunnel)))
	mux.Handle("GET /v1/routes", s.auth(http.HandlerFunc(s.listRoutes)))
	mux.Handle("POST /v1/routes", s.auth(http.HandlerFunc(s.createRoute)))
	mux.Handle("DELETE /v1/routes", s.auth(http.HandlerFunc(s.deleteRoute)))
	mux.Handle("GET /v1/metrics", s.auth(http.HandlerFunc(s.metricsJSON)))
	mux.Handle("GET /metrics", s.auth(http.HandlerFunc(s.metricsPrometheus)))
	return s.securityHeaders(mux)
}

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 || len(r.TLS.VerifiedChains) == 0 {
			writeError(w, http.StatusUnauthorized, "client certificate required")
			return
		}
		parts := strings.SplitN(r.Header.Get("Authorization"), " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || len(parts[1]) != len(s.token) ||
			subtle.ConstantTimeCompare([]byte(parts[1]), []byte(s.token)) != 1 {
			writeError(w, http.StatusUnauthorized, "invalid bearer token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) listTunnels(w http.ResponseWriter, r *http.Request) {
	items, err := network.List(r.Context(), s.runner)
	if err != nil {
		s.logger.Error("tunnel listing failed", "error", err)
		writeError(w, http.StatusInternalServerError, "cannot list tunnels")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) createTunnel(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32*1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var input network.Tunnel
	if err := decoder.Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid tunnel request")
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "request must contain one JSON object")
		return
	}
	link, err := network.Create(r.Context(), s.runner, input)
	if err != nil {
		s.logger.Warn("tunnel creation failed", "name", input.Name, "type", input.Type, "error", err)
		switch {
		case strings.Contains(err.Error(), "already exists"):
			writeError(w, http.StatusConflict, "interface already exists")
		case strings.Contains(err.Error(), "unsupported") || strings.Contains(err.Error(), "invalid") || strings.Contains(err.Error(), "requires") || strings.Contains(err.Error(), "must be") || strings.Contains(err.Error(), "only valid") || strings.Contains(err.Error(), "between") || strings.Contains(err.Error(), "unique") || strings.Contains(err.Error(), "at most"):
			writeError(w, http.StatusUnprocessableEntity, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "tunnel operation failed")
		}
		return
	}
	writeJSON(w, http.StatusCreated, link)
}

func (s *Server) deleteTunnel(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := network.Delete(r.Context(), s.runner, name); err != nil {
		s.logger.Warn("tunnel deletion failed", "name", name, "error", err)
		if strings.Contains(err.Error(), "not found") {
			writeError(w, http.StatusNotFound, "tunnel not found")
		} else if strings.Contains(err.Error(), "invalid") {
			writeError(w, http.StatusUnprocessableEntity, "invalid interface name")
		} else {
			writeError(w, http.StatusInternalServerError, "tunnel operation failed")
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listRoutes(w http.ResponseWriter, r *http.Request) {
	routes, err := network.ListRoutes(r.Context(), s.runner)
	if err != nil {
		s.logger.Error("route listing failed", "error", err)
		writeError(w, http.StatusInternalServerError, "cannot list managed routes")
		return
	}
	writeJSON(w, http.StatusOK, routes)
}

func (s *Server) createRoute(w http.ResponseWriter, r *http.Request) {
	var input network.Route
	if !decodeJSON(w, r, &input) {
		return
	}
	created, err := network.CreateRoute(r.Context(), s.runner, input)
	if err != nil {
		s.logger.Warn("route creation failed", "destination", input.Destination, "table", input.Table, "error", err)
		if strings.Contains(err.Error(), "already exists") {
			writeError(w, http.StatusConflict, "managed route already exists")
		} else if routeRequestError(err) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
		} else {
			writeError(w, http.StatusInternalServerError, "route operation failed")
		}
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) deleteRoute(w http.ResponseWriter, r *http.Request) {
	var input network.Route
	if !decodeJSON(w, r, &input) {
		return
	}
	if err := network.DeleteRoute(r.Context(), s.runner, input); err != nil {
		s.logger.Warn("route deletion failed", "destination", input.Destination, "table", input.Table, "error", err)
		if strings.Contains(err.Error(), "not found") {
			writeError(w, http.StatusNotFound, "managed route not found")
		} else if routeRequestError(err) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
		} else {
			writeError(w, http.StatusInternalServerError, "route operation failed")
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) metricsJSON(w http.ResponseWriter, r *http.Request) {
	snapshot, err := monitor.Collect(r.Context(), s.runner)
	if err != nil {
		s.logger.Error("metrics collection failed", "error", err)
		writeError(w, http.StatusInternalServerError, "cannot collect node metrics")
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (s *Server) metricsPrometheus(w http.ResponseWriter, r *http.Request) {
	snapshot, links, err := monitor.CollectWithLinks(r.Context(), s.runner)
	if err != nil {
		s.logger.Error("metrics collection failed", "error", err)
		writeError(w, http.StatusInternalServerError, "cannot collect node metrics")
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, monitor.Prometheus(snapshot, links))
}

func decodeJSON(w http.ResponseWriter, r *http.Request, destination any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 32*1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "request must contain one JSON object")
		return false
	}
	return true
}

func routeRequestError(err error) bool {
	message := err.Error()
	for _, fragment := range []string{"must", "not supported", "out of range", "families", "requires", "valid", "only", "does not exist"} {
		if strings.Contains(message, fragment) {
			return true
		}
	}
	return false
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, code int, message string) {
	writeJSON(w, code, map[string]string{"detail": message})
}

func (s *Server) checkLink(w http.ResponseWriter, r *http.Request) {
	result, err := network.Check(r.Context(), s.runner, r.PathValue("name"))
	if err != nil {
		writeError(w, 422, "cannot check tunnel")
		return
	}
	writeJSON(w, 200, result)
}
