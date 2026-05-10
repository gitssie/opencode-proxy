package config

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/opencode-proxy/shared"
)

// mockAuth implements shared.Authenticator for testing.
type mockAuth struct{}

func (m *mockAuth) Verify(token string) (string, error) {
	if token == "valid-token" {
		return "user1", nil
	}
	return "", fmt.Errorf("invalid")
}

// mockStorage implements shared.ConfigStorage for testing.
type mockStorage struct{}

func (m *mockStorage) Get(userID, orgID string) ([]byte, error) {
	if userID == "user1" {
		return []byte(`{"model":"test"}`), nil
	}
	return nil, nil
}

// emptyStorage returns nil for all users (simulates config not found).
type emptyStorage struct{}

func (e *emptyStorage) Get(userID, orgID string) ([]byte, error) {
	return nil, nil
}

func newTestServer(auth shared.Authenticator, storage shared.ConfigStorage) *Server {
	return &Server{
		auth:    auth,
		storage: storage,
		addr:    ":0",
	}
}

func TestGetConfig(t *testing.T) {
	s := newTestServer(&mockAuth{}, &mockStorage{})

	req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()

	s.handleConfig(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: body=%s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != `{"model":"test"}` {
		t.Errorf("expected body %q, got %q", `{"model":"test"}`, rec.Body.String())
	}
}

func TestNoAuth(t *testing.T) {
	s := newTestServer(&mockAuth{}, &mockStorage{})

	req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
	rec := httptest.NewRecorder()

	s.handleConfig(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", rec.Code)
	}
}

func TestInvalidToken(t *testing.T) {
	s := newTestServer(&mockAuth{}, &mockStorage{})

	req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
	req.Header.Set("Authorization", "Bearer bad-token")
	rec := httptest.NewRecorder()

	s.handleConfig(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", rec.Code)
	}
}

func TestNotFound(t *testing.T) {
	s := newTestServer(&mockAuth{}, &emptyStorage{})

	req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()

	s.handleConfig(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d", rec.Code)
	}
}

func TestMethodNotAllowed(t *testing.T) {
	s := newTestServer(&mockAuth{}, &mockStorage{})

	req := httptest.NewRequest(http.MethodPost, "/api/config", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()

	s.handleConfig(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected status 405, got %d", rec.Code)
	}
}

func TestInvalidBearerPrefix(t *testing.T) {
	s := newTestServer(&mockAuth{}, &mockStorage{})

	req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
	req.Header.Set("Authorization", "Basic valid-token")
	rec := httptest.NewRecorder()

	s.handleConfig(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", rec.Code)
	}
}

func TestBearerWithoutToken(t *testing.T) {
	s := newTestServer(&mockAuth{}, &mockStorage{})

	req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
	req.Header.Set("Authorization", "Bearer ")
	rec := httptest.NewRecorder()

	s.handleConfig(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", rec.Code)
	}
}
