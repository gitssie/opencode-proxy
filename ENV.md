# Environment Variables

## Proxy
| Variable | Default | Description |
|----------|---------|-------------|
| `PROXY_LISTEN` | `:5432` | Proxy listen address |
| `PROXY_BACKEND` | `localhost:5432` | Upstream PostgreSQL host:port |
| `PROXY_SERVICE_USER` | `opencode` | Service user for backend PG auth |
| `PROXY_SERVICE_PASS` | (required) | Service user password |
| `PROXY_SERVICE_DB` | `opencode` | Default database name |
| `PROXY_TLS_CERT` | (empty) | TLS certificate path |
| `PROXY_TLS_KEY` | (empty) | TLS key path |
| `PROXY_ALLOWED_TOKENS` | (empty) | Comma-separated `user:token` pairs |
| `PROXY_JWT_SECRET` | (empty) | JWT HMAC secret |
| `PROXY_JWT_PUBLIC_KEY` | (empty) | JWT RSA public key file path |
| `PROXY_AUTH_CALLBACK_URL` | (empty) | External auth callback URL |
| `PROXY_USER_SCHEMA_PREFIX` | `sandbox_` | Prefix for per-user schemas |
| `PROXY_AUTO_MIGRATE` | `false` | Auto-create schemas on first connect |

## Config Server
| Variable | Default | Description |
|----------|---------|-------------|
| `CONFIG_LISTEN` | `:9080` | Config server listen address |
| `CONFIG_DB_URL` | (empty) | PostgreSQL URL for config storage |
| `CONFIG_DIR` | `config/users` | Filesystem config directory |
