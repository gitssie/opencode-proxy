-- ============================================================
-- OpenCode Proxy — PostgreSQL Schema Initialization
-- ============================================================
-- This file contains the DDL for all tables required by the proxy.
-- DDL is organized into two sections:
--   1. PUBLIC SCHEMA  — proxy-specific shared tables (run once at DB init)
--   2. SANDBOX SCHEMA — opencode mirror tables (run in each sandbox_<userID>)
--
-- Table names and column names in the SANDBOX section match opencode's
-- SQLite schemas exactly. Type mapping: INTEGER→BIGINT, text(json)→JSONB.
-- ============================================================

-- ============================================================
-- PUBLIC SCHEMA — proxy-specific tables
-- ============================================================

-- proxy_users: maps authentication tokens to user IDs
CREATE TABLE IF NOT EXISTS proxy_users (
    id           TEXT PRIMARY KEY,
    token_hash   TEXT NOT NULL UNIQUE,
    email        TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- remote_config: per-user per-org configuration (proxy-managed)
CREATE TABLE IF NOT EXISTS remote_config (
    user_id    TEXT NOT NULL,
    org_id     TEXT NOT NULL DEFAULT '',
    config     JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, org_id)
);
ALTER TABLE remote_config ENABLE ROW LEVEL SECURITY;
CREATE POLICY remote_config_isolation ON remote_config
    FOR ALL
    USING (user_id = current_setting('app.current_user_id', true)::TEXT)
    WITH CHECK (user_id = current_setting('app.current_user_id', true)::TEXT);

-- ============================================================
-- SANDBOX SCHEMA — opencode mirror tables (per-user isolation)
-- Run these CREATE TABLE statements inside each sandbox_<userID> schema.
-- Table names, column names, and PK structures match opencode exactly.
-- ============================================================

-- account: mirrors opencode src/account/account.sql.ts AccountTable
CREATE TABLE IF NOT EXISTS account (
    id             TEXT PRIMARY KEY,
    email          TEXT NOT NULL,
    url            TEXT NOT NULL,
    access_token   TEXT NOT NULL,
    refresh_token  TEXT NOT NULL,
    token_expiry   BIGINT,
    time_created   BIGINT NOT NULL,
    time_updated   BIGINT NOT NULL
);

-- account_state: mirrors opencode src/account/account.sql.ts AccountStateTable
CREATE TABLE IF NOT EXISTS account_state (
    id                BIGINT PRIMARY KEY,
    active_account_id TEXT REFERENCES account(id) ON DELETE SET NULL,
    active_org_id     TEXT
);

-- project: mirrors opencode src/project/project.sql.ts ProjectTable
CREATE TABLE IF NOT EXISTS project (
    id                 TEXT PRIMARY KEY,
    worktree           TEXT NOT NULL,
    vcs                TEXT,
    name               TEXT,
    icon_url           TEXT,
    icon_url_override  TEXT,
    icon_color         TEXT,
    time_created       BIGINT NOT NULL,
    time_updated       BIGINT NOT NULL,
    time_initialized   BIGINT,
    sandboxes          JSONB NOT NULL,
    commands           JSONB
);

-- workspace: mirrors opencode src/control-plane/workspace.sql.ts WorkspaceTable
CREATE TABLE IF NOT EXISTS workspace (
    id         TEXT PRIMARY KEY,
    type       TEXT NOT NULL,
    name       TEXT NOT NULL DEFAULT '',
    branch     TEXT,
    directory  TEXT,
    extra      JSONB,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE
);

-- session: mirrors opencode src/session/session.sql.ts SessionTable
CREATE TABLE IF NOT EXISTS session (
    id                TEXT PRIMARY KEY,
    project_id        TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    workspace_id      TEXT,
    parent_id         TEXT,
    slug              TEXT NOT NULL,
    directory         TEXT NOT NULL,
    path              TEXT,
    title             TEXT NOT NULL,
    version           TEXT NOT NULL,
    share_url         TEXT,
    summary_additions BIGINT,
    summary_deletions BIGINT,
    summary_files     BIGINT,
    summary_diffs     JSONB,
    revert            JSONB,
    permission        JSONB,
    time_created      BIGINT NOT NULL,
    time_updated      BIGINT NOT NULL,
    time_compacting   BIGINT,
    time_archived     BIGINT
);
CREATE INDEX IF NOT EXISTS session_project_idx ON session(project_id);
CREATE INDEX IF NOT EXISTS session_workspace_idx ON session(workspace_id);
CREATE INDEX IF NOT EXISTS session_parent_idx ON session(parent_id);

-- message: mirrors opencode src/session/session.sql.ts MessageTable
CREATE TABLE IF NOT EXISTS message (
    id           TEXT PRIMARY KEY,
    session_id   TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
    time_created BIGINT NOT NULL,
    time_updated BIGINT NOT NULL,
    data         JSONB NOT NULL
);
CREATE INDEX IF NOT EXISTS message_session_time_created_id_idx ON message(session_id, time_created, id);

-- part: mirrors opencode src/session/session.sql.ts PartTable
CREATE TABLE IF NOT EXISTS part (
    id           TEXT PRIMARY KEY,
    message_id   TEXT NOT NULL REFERENCES message(id) ON DELETE CASCADE,
    session_id   TEXT NOT NULL,
    time_created BIGINT NOT NULL,
    time_updated BIGINT NOT NULL,
    data         JSONB NOT NULL
);
CREATE INDEX IF NOT EXISTS part_message_id_id_idx ON part(message_id, id);
CREATE INDEX IF NOT EXISTS part_session_idx ON part(session_id);

-- todo: mirrors opencode src/session/session.sql.ts TodoTable
CREATE TABLE IF NOT EXISTS todo (
    session_id   TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
    content      TEXT NOT NULL,
    status       TEXT NOT NULL,
    priority     TEXT NOT NULL,
    position     BIGINT NOT NULL,
    time_created BIGINT NOT NULL,
    time_updated BIGINT NOT NULL,
    PRIMARY KEY (session_id, position)
);
CREATE INDEX IF NOT EXISTS todo_session_idx ON todo(session_id);

-- session_entry: mirrors opencode src/session/session.sql.ts SessionEntryTable
CREATE TABLE IF NOT EXISTS session_entry (
    id           TEXT PRIMARY KEY,
    session_id   TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
    type         TEXT NOT NULL,
    time_created BIGINT NOT NULL,
    time_updated BIGINT NOT NULL,
    data         JSONB NOT NULL
);
CREATE INDEX IF NOT EXISTS session_entry_session_idx ON session_entry(session_id);
CREATE INDEX IF NOT EXISTS session_entry_session_type_idx ON session_entry(session_id, type);
CREATE INDEX IF NOT EXISTS session_entry_time_created_idx ON session_entry(time_created);

-- permission: mirrors opencode src/session/session.sql.ts PermissionTable
CREATE TABLE IF NOT EXISTS permission (
    project_id   TEXT PRIMARY KEY REFERENCES project(id) ON DELETE CASCADE,
    time_created BIGINT NOT NULL,
    time_updated BIGINT NOT NULL,
    data         JSONB NOT NULL
);

-- event_sequence: mirrors opencode src/sync/event.sql.ts EventSequenceTable
CREATE TABLE IF NOT EXISTS event_sequence (
    aggregate_id TEXT PRIMARY KEY,
    seq          BIGINT NOT NULL
);

-- event: mirrors opencode src/sync/event.sql.ts EventTable
CREATE TABLE IF NOT EXISTS event (
    id           TEXT PRIMARY KEY,
    aggregate_id TEXT NOT NULL REFERENCES event_sequence(aggregate_id) ON DELETE CASCADE,
    seq          BIGINT NOT NULL,
    type         TEXT NOT NULL,
    data         JSONB NOT NULL
);

-- session_share: mirrors opencode src/share/share.sql.ts SessionShareTable
CREATE TABLE IF NOT EXISTS session_share (
    session_id   TEXT PRIMARY KEY REFERENCES session(id) ON DELETE CASCADE,
    id           TEXT NOT NULL,
    secret       TEXT NOT NULL,
    url          TEXT NOT NULL,
    time_created BIGINT NOT NULL,
    time_updated BIGINT NOT NULL
);
