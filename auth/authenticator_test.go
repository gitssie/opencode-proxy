package auth

import (
	"context"
	"testing"

	"github.com/opencode-proxy/shared"
)

func TestEmptyToken(t *testing.T) {
	a := &MultiAuthenticator{}
	_, err := a.Verify("")
	if err == nil {
		t.Fatal("expected error for empty token, got nil")
	}
}

func TestDevFallback(t *testing.T) {
	// MultiAuthenticator with no verifier set → dev fallback returns token as-is
	a := &MultiAuthenticator{}
	userID, err := a.Verify("dev-token-123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if userID != "dev-token-123" {
		t.Errorf("expected userID %q, got %q", "dev-token-123", userID)
	}
}

func TestStaticTokenVerifier(t *testing.T) {
	cfg := &shared.Config{
		AllowedTokens: "alice:tok1,bob:tok2",
	}
	a := NewAuthenticator(cfg)

	// Valid token for alice
	userID, err := a.Verify("tok1")
	if err != nil {
		t.Fatalf("unexpected error for tok1: %v", err)
	}
	if userID != "alice" {
		t.Errorf("expected userID %q, got %q", "alice", userID)
	}

	// Valid token for bob
	userID, err = a.Verify("tok2")
	if err != nil {
		t.Fatalf("unexpected error for tok2: %v", err)
	}
	if userID != "bob" {
		t.Errorf("expected userID %q, got %q", "bob", userID)
	}

	// Invalid token
	_, err = a.Verify("bad")
	if err == nil {
		t.Fatal("expected error for invalid token, got nil")
	}
}

func TestNoAuthConfigured(t *testing.T) {
	cfg := &shared.Config{}
	a := NewAuthenticator(cfg)

	userID, err := a.Verify("anything")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if userID != "anything" {
		t.Errorf("expected userID %q, got %q", "anything", userID)
	}
}

func TestStaticTokenVerifierEmptyToken(t *testing.T) {
	cfg := &shared.Config{
		AllowedTokens: "alice:tok1",
	}
	a := NewAuthenticator(cfg)

	_, err := a.Verify("")
	if err == nil {
		t.Fatal("expected error for empty token, got nil")
	}
}

func TestStaticTokenVerifierWhitespaceInConfig(t *testing.T) {
	cfg := &shared.Config{
		AllowedTokens: "  alice : tok1 , bob : tok2  ",
	}
	a := NewAuthenticator(cfg)

	userID, err := a.Verify("tok1")
	if err != nil {
		t.Fatalf("unexpected error for tok1: %v", err)
	}
	if userID != "alice" {
		t.Errorf("expected userID %q, got %q", "alice", userID)
	}
}

func TestStaticTokenVerifierEmptyPair(t *testing.T) {
	cfg := &shared.Config{
		AllowedTokens: "alice:tok1,,bob:tok2",
	}
	a := NewAuthenticator(cfg)

	userID, err := a.Verify("tok1")
	if err != nil {
		t.Fatalf("unexpected error for tok1: %v", err)
	}
	if userID != "alice" {
		t.Errorf("expected userID %q, got %q", "alice", userID)
	}
}

func TestStaticTokenVerifierFuncDirect(t *testing.T) {
	vf := staticTokenVerifier("alice:tok1")
	userID, err := vf(context.Background(), "tok1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if userID != "alice" {
		t.Errorf("expected userID %q, got %q", "alice", userID)
	}
}
