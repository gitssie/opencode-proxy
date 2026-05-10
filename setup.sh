#!/usr/bin/env bash
set -euo pipefail

echo "=== opencode-proxy sandbox setup ==="

# Generate a random token if not set
TOKEN="${PROXY_TOKEN:-$(openssl rand -hex 32)}"
echo "Using token: $TOKEN"

# Build the Go binary
cd "$(dirname "$0")"
go build -o opencode-proxy .

# Create config directories
mkdir -p config/users

# Create a default user config
cat > "config/users/user_local.json" <<EOF
{
  "model": "anthropic/claude-sonnet-4-20250514",
  "provider": {
    "anthropic": {
      "apiKey": "\${ANTHROPIC_API_KEY:-}"
    }
  }
}
EOF

# Write token to .env for docker-compose
cat > .env <<EOF
PROXY_SERVICE_PASS=devpassword
PROXY_ALLOWED_TOKENS=user_local:${TOKEN}
EOF

echo ""
echo "Setup complete! Start with:"
echo "  ./opencode-proxy"
echo "  or: docker compose up -d"
echo ""
echo "Token for opencode: $TOKEN"
echo "Connection: postgres://user_local:${TOKEN}@localhost:5432/opencode"
echo "Config API: http://localhost:9080/api/config"
