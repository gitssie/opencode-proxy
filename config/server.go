package config

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"github.com/opencode-proxy/shared"
)

// Server serves the /api/config HTTP endpoint with bearer-token authentication.
type Server struct {
	auth    shared.Authenticator
	storage shared.ConfigStorage
	addr    string
}

// NewServer creates a new config Server with the given authenticator, storage,
// and listen address.
func NewServer(auth shared.Authenticator, storage shared.ConfigStorage, addr string) *Server {
	return &Server{
		auth:    auth,
		storage: storage,
		addr:    addr,
	}
}

// Start begins listening on the configured address and blocks until the server
// stops.
func (s *Server) Start() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/config", s.handleConfig)
	log.Printf("config server listening on %s", s.addr)
	return http.ListenAndServe(s.addr, mux)
}

// handleConfig handles GET /api/config requests with bearer-token
// authentication.
func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	authHeader := r.Header.Get("Authorization")
	if authHeader == "" {
		writeJSONError(w, http.StatusUnauthorized, "missing authorization header")
		return
	}

	token, ok := strings.CutPrefix(authHeader, "Bearer ")
	if !ok || token == "" {
		writeJSONError(w, http.StatusUnauthorized, "invalid token")
		return
	}

	userID, err := s.auth.Verify(token)
	if err != nil {
		writeJSONError(w, http.StatusUnauthorized, "invalid token")
		return
	}

	orgID := r.Header.Get("x-org-id")

	config, err := s.storage.Get(userID, orgID)
	if err != nil || len(config) == 0 {
		writeJSONError(w, http.StatusNotFound, "config not found")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(config)
}

// writeJSONError writes a JSON-encoded error response with the given HTTP
// status code and message.
func writeJSONError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
