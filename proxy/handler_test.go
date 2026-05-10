package proxy

import (
	"bytes"
	"net"
	"testing"

	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/opencode-proxy/shared"
)

func TestSanitizeSQL(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "no special chars",
			input:    "simple_user",
			expected: "simple_user",
		},
		{
			name:     "single quote",
			input:    "user'name",
			expected: "user''name",
		},
		{
			name:     "multiple single quotes",
			input:    "it's o'brien",
			expected: "it''s o''brien",
		},
		{
			name:     "already escaped",
			input:    "user''name",
			expected: "user''''name",
		},
		{
			name:     "empty string",
			input:    "",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := SanitizeSQL(tt.input)
			if got != tt.expected {
				t.Errorf("SanitizeSQL(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestSendErr(t *testing.T) {
	// Write the ErrorResponse into a buffer using Backend.Send.
	var buf bytes.Buffer
	be := pgproto3.NewBackend(&bytes.Buffer{}, &buf)
	sendErr(be, "test error message")
	be.Flush() // Backend.Send buffers; flush to commit to the underlying writer.

	// Parse the written bytes with Frontend.Receive.
	reader := bytes.NewReader(buf.Bytes())
	fe := pgproto3.NewFrontend(reader, &bytes.Buffer{})
	msg, err := fe.Receive()
	if err != nil {
		t.Fatalf("receive error: %v", err)
	}

	errResp, ok := msg.(*pgproto3.ErrorResponse)
	if !ok {
		t.Fatalf("expected *pgproto3.ErrorResponse, got %T", msg)
	}

	if errResp.Severity != "FATAL" {
		t.Errorf("expected severity %q, got %q", "FATAL", errResp.Severity)
	}
	if errResp.Code != "XX000" {
		t.Errorf("expected code %q, got %q", "XX000", errResp.Code)
	}
	if errResp.Message != "test error message" {
		t.Errorf("expected message %q, got %q", "test error message", errResp.Message)
	}
}

func TestNewListener(t *testing.T) {
	cfg := &shared.Config{
		Listen: ":0",
	}
	ln, err := NewListener(cfg)
	if err != nil {
		t.Fatalf("NewListener failed: %v", err)
	}
	defer ln.Close()

	// Explicit net.Addr reference — needed because the compiler's
	// unused-import check does not track inferred types.
	var addr net.Addr = ln.Addr()
	if addr.String() == "" {
		t.Error("expected non-empty listener address")
	}
}

func TestNewListenerTCPAddr(t *testing.T) {
	cfg := &shared.Config{
		Listen: ":0",
	}
	ln, err := NewListener(cfg)
	if err != nil {
		t.Fatalf("NewListener failed: %v", err)
	}
	defer ln.Close()

	addr := ln.Addr()
	if addr.Network() != "tcp" {
		t.Errorf("expected network tcp, got %s", addr.Network())
	}
}
