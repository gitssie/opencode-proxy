# opencode-proxy 设计文档

## 1. 概述

### 1.1 问题

- opencode 的 `AccountStateTable.id = 1` 是硬编码单例，多个用户共享同一个 PostgreSQL 时必然冲突
- `ON CONFLICT (id)` 在 `(id)` 不是有效唯一约束时会报错（复合主键场景）
- opencode 依赖 `/api/config` 拉取远程配置，但本地 sandbox 没有 OAuth 流程，无法获取 bearer token
- 本地 sandbox 不希望走完整的 OAuth Device Code 流程

### 1.2 目标

- **零改动 opencode 代码**，通过外部组件解决所有问题
- PostgreSQL Wire Protocol Proxy：token 认证 + RLS 隔离
- `/api/config` 端点：为 sandbox 提供配置下发
- 支持本地 sandbox 开箱即用，也支持服务端多租户部署

### 1.3 架构总览

```
┌──────────────────────────────────────────────────┐
│                   opencode CLI                    │
│  (uses PG client with token-as-password hack)     │
│  (fetches config from /api/config)                │
└──────────┬───────────────────────────┬────────────┘
           │ PG wire (token as pwd)    │ HTTP
           ▼                           ▼
┌──────────────────────┐    ┌──────────────────────┐
│   PostgreSQL Proxy   │    │   Config Server       │
│   (port 5432)        │    │   (port 9080)         │
│                      │    │                       │
│   - auth: token→uid  │    │   - auth: bearer      │
│   - inject RLS var   │    │   - serve per-user    │
│   - relay to real PG │    │     config            │
└──────────┬───────────┘    └──────────────────────┘
           │ PG wire (service user)
           ▼
┌──────────────────────────────────────────────────┐
│               PostgreSQL                          │
│                                                   │
│   - RLS policies on every table                   │
│   - app.current_user_id for row identity          │
│   - one schema per sandbox (optional)              │
│   - users table mapping token hash→uid             │
└──────────────────────────────────────────────────┘
```

---

## 2. PostgreSQL Proxy

### 2.1 连接流程

```
Client                     Proxy                     PostgreSQL
  │                         │                          │
  │──── StartupMessage ────▶│                          │
  │   (user=alice, db=x)    │                          │
  │                         │                          │
  │◀── AuthCleartextPwd ────│                          │
  │                         │                          │
  │──── PasswordMessage ───▶│                          │
  │   (token string)        │                          │
  │                         │                          │
  │                    ┌────┴─────┐                    │
  │                    │ verify   │                    │
  │                    │ token→uid│                    │
  │                    └────┬─────┘                    │
  │                         │                          │
  │                         │──── StartupMessage ─────▶│
  │                         │   (service_user, db)     │
  │                         │                          │
  │                         │◀── Auth methods ─────────│
  │                         │                          │
  │                         │──── PasswordMessage ────▶│
  │                         │   (service password)     │
  │                         │                          │
  │                         │◀── AuthOK ───────────────│
  │                         │                          │
  │                         │──── Query ──────────────▶│
  │                         │ SET app.current_user_id  │
  │                         │   = 'uid_xxx'            │
  │                         │                          │
  │                         │◀── ReadyForQuery ────────│
  │                         │                          │
  │◀── AuthOK ──────────────│                          │
  │◀── ReadyForQuery ───────│                          │
  │                         │                          │
  │══════ Bidirectional Relay ═══════════════════════▶│
```

### 2.2 认证机制

**客户端侧（发给 Proxy）：**
- Client 发 `PasswordMessage` 内容为 JWT / opaque token
- Proxy 将其解释为身份令牌，而非 PG 密码

**后端侧（Proxy 发给 PG）：**
- Proxy 使用固定 service user + 密码连接 PostgreSQL
- 支持所有 PG 认证方式：cleartext、md5、scram-sha-256

**Token 验证接口：**

```go
type TokenClaims struct {
    Sub     string   `json:"sub"`     // user_id
    Email   string   `json:"email"`
    Scopes  []string `json:"scopes"`
    Expiry  int64    `json:"exp"`
}
```

验证方式（按优先级）：
1. **JWT** — 使用配置的 public key / HMAC secret 验证签名
2. **Static token** — 查 `users` 表，匹配 bcrypt 哈希
3. **HTTP callback** — 调用外部 auth service 验证

本地 sandbox 默认使用 static token 模式。

### 2.3 RLS 注入

Proxy 在 backend auth 完成后、通知 client 之前，执行：

```sql
SET app.current_user_id = 'user_xxxxx';
SET app.current_org_id  = 'org_yyyy';   -- optional
```

PostgreSQL RLS 策略使用这些 session 变量来过滤行：

```sql
CREATE POLICY user_isolation ON account_state
    FOR ALL
    USING (current_setting('app.current_user_id') = user_id)
    WITH CHECK (current_setting('app.current_user_id') = user_id);
```

### 2.4 流量中继

- 两个 goroutine：client→backend 和 backend→client
- `chan struct{}` (quit) 协调关闭
- 不解析/修改 relay 中的 PG 消息（性能最佳）
- **例外**：可选的 `Query` 拦截，用于重写或拒绝特定 SQL

---

## 3. Config Server

### 3.1 API 定义

```
GET /api/config
Authorization: Bearer <token>
x-org-id: <org_id>          (optional)
```

**响应 200：**
```json
{
  "config": {
    "model": "anthropic/claude-sonnet-4-20250514",
    "provider": {
      "anthropic": {
        "apiKey": "sk-..."
      }
    },
    "agent": {
      "build": {
        "model": "anthropic/claude-sonnet-4-20250514"
      }
    }
  }
}
```

**响应 404：** 用户没有远程配置

### 3.2 鉴权

Config Server 和 PG Proxy 共享相同的 token 验证逻辑：

```go
type Authenticator interface {
    Verify(token string) (userID string, err error)
}
```

- JWT token 直接在 Config Server 本地验证（无外部依赖）
- Static token 查共享数据库
- 两种服务共享同一个 `users` 表

### 3.3 配置存储

配置存储在后端 PostgreSQL `remote_config` 表中：

```sql
CREATE TABLE remote_config (
    user_id    TEXT NOT NULL,
    org_id     TEXT,           -- NULL = personal config
    config     JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, COALESCE(org_id, ''))
);
```

当 `x-org-id` 不存在时，回退到 `org_id IS NULL` 的个人配置。

也支持通过文件系统加载（本地开发场景）：

```yaml
# config/users/alice.yaml
model: anthropic/claude-sonnet-4-20250514
provider:
  anthropic:
    apiKey: sk-xxx
```

---

## 4. 数据库 Schema 与 RLS

### 4.1 核心表

```sql
-- 用户表（Proxy + Config Server 共享）
CREATE TABLE proxy_users (
    id           TEXT PRIMARY KEY,       -- user_xxxx
    token_hash   TEXT NOT NULL UNIQUE,   -- bcrypt(token)
    email        TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 用于 opencode 的 account_state 替代
CREATE TABLE user_account_state (
    user_id          TEXT PRIMARY KEY,
    active_account_id TEXT,
    active_org_id    TEXT
);

-- opencode 的 account 表（替代 AccountTable）
CREATE TABLE user_account (
    id             TEXT NOT NULL,
    user_id        TEXT NOT NULL,
    email          TEXT NOT NULL,
    url            TEXT NOT NULL,
    access_token   TEXT NOT NULL,
    refresh_token  TEXT NOT NULL,
    token_expiry   BIGINT,
    time_created   INTEGER NOT NULL DEFAULT (EXTRACT(EPOCH FROM NOW()) * 1000),
    time_updated   INTEGER NOT NULL DEFAULT (EXTRACT(EPOCH FROM NOW()) * 1000),
    PRIMARY KEY (user_id, id)
);

-- RLS policy
ALTER TABLE user_account ENABLE ROW LEVEL SECURITY;
CREATE POLICY user_account_isolation ON user_account
    FOR ALL
    USING (user_id = current_setting('app.current_user_id')::TEXT)
    WITH CHECK (user_id = current_setting('app.current_user_id')::TEXT);
```

### 4.2 opencode AccountStateTable 冲突的终结方案

**方案 A（推荐）：每个 sandbox 一个独立 PG schema**

```
sandbox_alice: 所有表在 alice schema 下
sandbox_bob:   所有表在 bob schema 下
```

Proxy 在启动时通过 `SET search_path TO sandbox_<user_id>` 隔离：
- `AccountStateTable.id = 1` 在每个 schema 内独立，无冲突
- 不需要改 opencode 任何代码
- 天然物理隔离，RLS 甚至不是必须的

**方案 B（不隔离 schema，适合服务端）：RLS + 复合主键**

- `account_state` 加 `user_id` 列，复合主键 `(id, user_id)`
- 需要 opencode 写入时也带上 `user_id`… 但这需要改代码

**方案 A 的缺点：**
- 每个用户有独立的 schema，意味着迁移要跑 N 次
- Proxy 需要在首次连接时自动创建 schema 并跑 migration

**方案 A 的优点：**
- 完全零改动 opencode
- 强隔离，一个用户出错不影响他人
- 简单，心智负担低

### 4.3 Schema 自动初始化（推荐方案）

Proxy 首次检测到用户连接时：

```sql
-- 检查用户 schema 是否存在
SELECT schema_name FROM information_schema.schemata
WHERE schema_name = 'sandbox_' || quote_ident(user_id);

-- 不存在则创建
CREATE SCHEMA sandbox_<user_id>;

-- 在该 schema 下执行所有 opencode migration DDL
-- 从 opencode 的 migration/ 目录读取 .sql 文件执行
-- 设置 search_path
SET search_path TO sandbox_<user_id>, public;
```

---

## 5. 部署方案

### 5.1 本地 Sandbox（开箱即用）

```
┌───────────────────────────────────────────┐
│               docker-compose               │
│                                            │
│  PostgreSQL  ◀── Proxy(:5432)  ◀── opencode│
│                           │                │
│              Config Server(:9080) ◀── opencode│
│                           │                │
│              Setup Script                  │
│              1. 创建 proxy user            │
│              2. 生成 token                 │
│              3. 注入 auth.json             │
│              4. 注入 opencode.json         │
└───────────────────────────────────────────┘
```

**Setup 脚本逻辑：**

```bash
# 1. 在 PG 中创建用户
psql $DATABASE_URL <<SQL
INSERT INTO proxy_users (id, token_hash, email)
VALUES ('user_local', bcrypt('$TOKEN'), 'local@dev.local')
ON CONFLICT DO NOTHING;
SQL

# 2. 写入 opencode auth.json
cat > ~/.local/share/opencode/auth.json <<EOF
{
  "local": {
    "type": "api",
    "key": "$TOKEN",
    "metadata": {
      "url": "http://localhost:9080"
    }
  }
}
EOF

# 3. 写入 opencode.json（指向本地 config server）
cat > ~/.config/opencode/opencode.json <<EOF
{
  "enterprise": {
    "url": "http://localhost:9080"
  }
}
EOF

# 4. 启动 proxy + config server
docker compose up -d
```

### 5.2 服务端多租户部署

```
LB ─┬─ Proxy(:5432) ──┬─ PostgreSQL (primary)
    ├─ Proxy(:5432)    │
    └─ Config Server   └─ PostgreSQL (replica, for config reads)
```

- Proxy 无状态，可水平扩展
- Config Server 无状态，可水平扩展
- 共享同一个 `proxy_users` 表（或 JWT public key）
- RLS / schema 隔离取决于选型

### 5.3 环境变量

| 变量 | 默认值 | 说明 |
|------|--------|------|
| `PROXY_LISTEN` | `:5432` | Proxy 监听地址 |
| `PROXY_BACKEND` | `localhost:5432` | 上游 PG 地址 |
| `PROXY_SERVICE_USER` | `opencode` | 连接 PG 的服务用户 |
| `PROXY_SERVICE_PASS` | (必填) | 服务用户密码 |
| `PROXY_SERVICE_DB` | `opencode` | 默认数据库 |
| `CONFIG_LISTEN` | `:9080` | Config Server 监听地址 |
| `CONFIG_DB_URL` | (可选) | 配置存储数据库 |
| `PROXY_ALLOWED_TOKENS` | (可选) | 静态 token 列表 user1:token1,user2:token2 |
| `PROXY_JWT_PUBLIC_KEY` | (可选) | JWT 公钥文件路径 |
| `PROXY_AUTH_CALLBACK_URL` | (可选) | 外部 auth 回调 URL |
| `PROXY_USER_SCHEMA_PREFIX` | `sandbox_` | 用户 schema 前缀 |
| `PROXY_AUTO_MIGRATE` | `false` | 是否自动执行 schema 迁移 |

---

## 6. 安全考虑

1. **最小权限**：Proxy 使用的 service user 只应有 `CONNECT` + `SET session_variables` + 在用户 schema 内的 DDL/DML 权限。不应该能访问 `pg_hba.conf` 或其他管理表。

2. **Token 传输**：PG wire protocol 中 password 字段是明文传输的（cleartext authentication）。如果 Proxy 和 Client 不在同一台机器，应该使用 TLS：
   - Proxy 监听时启用 TLS（`pgproto3` 支持 SSLRequest）
   - 或者 Client 和 Proxy 之间走 SSH 隧道/VPN

3. **SQL 注入防御**：`SET app.current_user_id = '...'` 中的 user_id 必须做引号转义，或者使用 `set_config('app.current_user_id', $1, true)` prepared statement。

4. **Token 存储**：`auth.json` 是 0600 权限。Config Server 返回的 `apiKey` 是敏感信息，必须通过 HTTPS 传输。

5. **RLS 兜底**：即使 Proxy 被绕过直连 PG，没有 `app.current_user_id` session variable 的查询将返回空行（取决于 RLS 策略定义）。

---

## 7. 实现路线图

### Phase 1: PG Proxy 核心（当前已有原型）
- [x] pgproto3 startup/cleartext auth/relay 基础流程
- [ ] Token 验证（JWT + static token）
- [ ] RLS session variable 注入
- [ ] SASL (scram-sha-256) 后端认证完善
- [ ] 连接超时和健康检查
- [ ] TLS 支持

### Phase 2: Config Server
- [ ] Go HTTP server with `/api/config` endpoint
- [ ] Bearer token auth（共享 Proxy 的验证逻辑）
- [ ] PG 后端配置存储（remote_config 表）
- [ ] 404 fallback 处理

### Phase 3: Schema 管理
- [ ] 自动 schema 创建
- [ ] opencode migration DDL 执行
- [ ] search_path 隔离

### Phase 4: 部署工具
- [ ] `docker-compose.yml` 一键部署
- [ ] setup.sh 本地 sandbox 初始化脚本
- [ ] opencode `auth.json` / `opencode.json` 自动注入

### Phase 5: 生产化
- [ ] 指标（Prometheus）
- [ ] 日志结构化
- [ ] 优雅关闭
- [ ] 连接池

---

## 8. 现有代码（main.go）与本设计的一致性分析

| 功能 | 当前状态 | 需要改动 |
|------|---------|---------|
| PG wire handshake | ✅ 已实现 | 微调 |
| Cleartext auth | ✅ 已实现 | 保留 |
| Token → user_id | ⚠️ `verifyToken` 占位 | 实现 JWT/static/callback |
| Backend auth (md5, scram) | ✅ 已实现 | 保留 |
| RLS SET | ✅ 已实现 | escape user_id |
| Bidirectional relay | ✅ 已实现 | 保留 |
| SASL support | ✅ 已实现 | 修复 `scram` import path |
| TLS | ❌ | 新增 |
| Config Server | ❌ | 新增文件 |
| Schema auto-create | ❌ | 新增 |
| Graceful shutdown | ❌ | 新增 signal handler |

当前 `main.go` 的核心流程正确，可以作为 Phase 1 的基础。
