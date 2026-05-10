package auth

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/opencode-proxy/shared"
)

// VerifierFunc verifies an auth token and returns the associated user ID.
type VerifierFunc func(ctx context.Context, token string) (string, error)

// MultiAuthenticator holds a single active verifier and dispatches Verify calls to it.
type MultiAuthenticator struct {
	verifier VerifierFunc
}

// NewAuthenticator selects the active verifier based on the configuration:
//
//	Priority 1: JWT (JWTPublicKey or JWTSecret)
//	Priority 2: static tokens (AllowedTokens)
//	Priority 3: HTTP callback (AuthCallbackURL)
//	Fallback:  nil verifier → Verify returns the token as-is (development mode).
func NewAuthenticator(cfg *shared.Config) *MultiAuthenticator {
	a := &MultiAuthenticator{}

	switch {
	case cfg.JWTPublicKey != "" || cfg.JWTSecret != "":
		a.verifier = jwtVerifier(cfg)
	case cfg.AllowedTokens != "":
		a.verifier = staticTokenVerifier(cfg.AllowedTokens)
	case cfg.AuthCallbackURL != "":
		a.verifier = httpCallbackVerifier(cfg.AuthCallbackURL)
	}

	return a
}

// Verify implements the shared.Authenticator interface. It validates the token
// using the configured verifier. If no verifier is configured the token is
// returned as-is (development fallback).
func (a *MultiAuthenticator) Verify(token string) (string, error) {
	if token == "" {
		return "", fmt.Errorf("empty token")
	}
	if a.verifier == nil {
		return token, nil // dev fallback
	}
	return a.verifier(context.Background(), token)
}

// jwtVerifier returns a VerifierFunc that parses and validates a JWT using
// either HMAC-SHA256 (HS256) or RSA-SHA256 (RS256) based on the config.
func jwtVerifier(cfg *shared.Config) VerifierFunc {
	if cfg.JWTSecret != "" {
		secret := []byte(cfg.JWTSecret)
		return func(ctx context.Context, token string) (string, error) {
			return verifyHS256(token, secret)
		}
	}

	return func(ctx context.Context, token string) (string, error) {
		return verifyRS256(token, cfg.JWTPublicKey)
	}
}

// verifyHS256 validates an HS256 JWT: base64url-decode, HMAC-SHA256 signature
// check, expiry check, and returns the "sub" claim.
func verifyHS256(token string, secret []byte) (string, error) {
	headerPayload, sigBytes, err := splitJWT(token)
	if err != nil {
		return "", err
	}

	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(headerPayload))
	expectedSig := mac.Sum(nil)

	if !hmac.Equal(expectedSig, sigBytes) {
		return "", fmt.Errorf("invalid JWT signature")
	}

	return parseJWTClaims(token)
}

// verifyRS256 validates an RS256 JWT: reads the PEM-encoded RSA public key from
// disk, verifies the PKCS1v15 signature, checks expiry, and returns "sub".
func verifyRS256(token, publicKeyPath string) (string, error) {
	headerPayload, sigBytes, err := splitJWT(token)
	if err != nil {
		return "", err
	}

	pubKey, err := loadRSAPublicKey(publicKeyPath)
	if err != nil {
		return "", fmt.Errorf("failed to load public key: %w", err)
	}

	hash := sha256.Sum256([]byte(headerPayload))
	if err := rsa.VerifyPKCS1v15(pubKey, crypto.SHA256, hash[:], sigBytes); err != nil {
		return "", fmt.Errorf("invalid JWT signature: %w", err)
	}

	return parseJWTClaims(token)
}

// splitJWT splits a JWT into its three base64url-encoded parts and decodes the
// signature. Returns the "header.payload" string and the raw signature bytes.
func splitJWT(token string) (headerPayload string, sigBytes []byte, err error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", nil, fmt.Errorf("invalid JWT: expected 3 parts, got %d", len(parts))
	}

	headerPayload = parts[0] + "." + parts[1]

	sigBytes, err = base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return "", nil, fmt.Errorf("invalid JWT signature encoding: %w", err)
	}

	return headerPayload, sigBytes, nil
}

// parseJWTClaims decodes the JWT payload, unmarshals it as TokenClaims,
// validates the expiry, and returns the "sub" claim.
func parseJWTClaims(token string) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", fmt.Errorf("invalid JWT")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", fmt.Errorf("invalid JWT payload encoding: %w", err)
	}

	var claims shared.TokenClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return "", fmt.Errorf("invalid JWT payload: %w", err)
	}

	if claims.Expiry > 0 && time.Unix(claims.Expiry, 0).Before(time.Now()) {
		return "", fmt.Errorf("JWT token expired")
	}

	if claims.Sub == "" {
		return "", fmt.Errorf("JWT missing sub claim")
	}

	return claims.Sub, nil
}

// loadRSAPublicKey reads a PEM file and returns an *rsa.PublicKey. It tries
// PKIX (SubjectPublicKeyInfo) first, then falls back to PKCS#1.
func loadRSAPublicKey(path string) (*rsa.PublicKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading public key file: %w", err)
	}

	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("failed to parse PEM block from public key")
	}

	// Try PKIX format first (BEGIN PUBLIC KEY)
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err == nil {
		rsaPub, ok := pub.(*rsa.PublicKey)
		if !ok {
			return nil, errors.New("public key is not an RSA key")
		}
		return rsaPub, nil
	}

	// Fall back to PKCS#1 format (BEGIN RSA PUBLIC KEY)
	rsaPub, err := x509.ParsePKCS1PublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("failed to parse RSA public key: %w", err)
	}

	return rsaPub, nil
}

// staticTokenVerifier builds a VerifierFunc that matches tokens against the
// AllowedTokens map. Format: "user1:token1,user2:token2".
func staticTokenVerifier(allowedTokens string) VerifierFunc {
	tokenMap := make(map[string]string)
	for _, pair := range strings.Split(allowedTokens, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		parts := strings.SplitN(pair, ":", 2)
		if len(parts) == 2 {
			userID := strings.TrimSpace(parts[0])
			tok := strings.TrimSpace(parts[1])
			tokenMap[tok] = userID
		}
	}

	return func(_ context.Context, token string) (string, error) {
		userID, ok := tokenMap[token]
		if !ok {
			return "", fmt.Errorf("invalid token")
		}
		return userID, nil
	}
}

// httpCallbackVerifier builds a VerifierFunc that POSTs the token to
// AuthCallbackURL and expects a 200 response with {"user_id": "..."}.
func httpCallbackVerifier(callbackURL string) VerifierFunc {
	client := &http.Client{Timeout: 10 * time.Second}

	return func(ctx context.Context, token string) (string, error) {
		type callbackReq struct {
			Token string `json:"token"`
		}
		bodyBytes, err := json.Marshal(callbackReq{Token: token})
		if err != nil {
			return "", fmt.Errorf("marshal callback body: %w", err)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, callbackURL, strings.NewReader(string(bodyBytes)))
		if err != nil {
			return "", fmt.Errorf("callback request creation: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")

		resp, err := client.Do(req)
		if err != nil {
			return "", fmt.Errorf("callback request failed: %w", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("callback returned %d", resp.StatusCode)
		}

		respBody, err := io.ReadAll(resp.Body)
		if err != nil {
			return "", fmt.Errorf("reading callback response: %w", err)
		}

		var result struct {
			UserID string `json:"user_id"`
		}
		if err := json.Unmarshal(respBody, &result); err != nil {
			return "", fmt.Errorf("parsing callback response: %w", err)
		}

		if result.UserID == "" {
			return "", fmt.Errorf("callback response missing user_id")
		}

		return result.UserID, nil
	}
}
