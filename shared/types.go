package shared

import "os"

// Authenticator verifies an auth token and returns the associated user ID.
// Used by both the proxy and the config server.
type Authenticator interface {
	Verify(token string) (userID string, err error)
}

// TokenClaims represents the claims extracted from a JWT token.
type TokenClaims struct {
	Sub    string   `json:"sub"`
	Email  string   `json:"email"`
	Scopes []string `json:"scopes"`
	Expiry int64    `json:"exp"`
}

// ConfigStorage loads configuration data for a given user and organisation.
// Used by the config server.
type ConfigStorage interface {
	Get(userID, orgID string) ([]byte, error)
}

// Config holds all configuration for the proxy and the config server.
type Config struct {
	Listen  string // proxy listen address e.g. ":5432"
	Backend string // upstream PG host:port e.g. "localhost:5432"

	ServiceUser string // PG service user
	ServicePass string // PG service password
	ServiceDB   string // default database

	// TLS
	TLSCert string // TLS certificate file path
	TLSKey  string // TLS key file path

	// Auth
	JWTPublicKey    string // JWT public key for token verification
	JWTSecret       string // HMAC secret for JWT verification
	AllowedTokens   string // comma-separated "user1:token1,user2:token2"
	AuthCallbackURL string // HTTP callback URL for external auth

	// Config server
	ConfigListen string // config server listen address e.g. ":9080"
	ConfigDBURL  string // PostgreSQL URL for config storage
	ConfigDir    string // filesystem config directory e.g. "config/users"

	// Schema
	UserSchemaPrefix string // prefix for per-user schemas e.g. "sandbox_"
	AutoMigrate      bool   // auto-create schemas on first connect
}

// Env reads an environment variable key, returning def if the variable is
// empty or unset.
func Env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// NewConfig populates a Config from environment variables with sensible
// defaults.
func NewConfig() *Config {
	return &Config{
		Listen:      Env("PROXY_LISTEN", ":5432"),
		Backend:     Env("PROXY_BACKEND", "localhost:5432"),
		ServiceUser: Env("PROXY_SERVICE_USER", "opencode"),
		ServicePass: Env("PROXY_SERVICE_PASS", ""),
		ServiceDB:   Env("PROXY_SERVICE_DB", "opencode"),
		TLSCert:     Env("PROXY_TLS_CERT", ""),
		TLSKey:      Env("PROXY_TLS_KEY", ""),
		JWTPublicKey:    Env("PROXY_JWT_PUBLIC_KEY", ""),
		JWTSecret:       Env("PROXY_JWT_SECRET", ""),
		AllowedTokens:   Env("PROXY_ALLOWED_TOKENS", ""),
		AuthCallbackURL: Env("PROXY_AUTH_CALLBACK_URL", ""),
		ConfigListen:    Env("CONFIG_LISTEN", ":9080"),
		ConfigDBURL:     Env("CONFIG_DB_URL", ""),
		ConfigDir:       Env("CONFIG_DIR", "config/users"),
		UserSchemaPrefix: Env("PROXY_USER_SCHEMA_PREFIX", "sandbox_"),
		AutoMigrate:      Env("PROXY_AUTO_MIGRATE", "false") == "true",
	}
}
