package schema

import (
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgproto3"
)

// InitSchema creates the sandbox_<userID> schema if it doesn't exist,
// runs the INIT.sql DDL, and sets search_path.
// Designed to be called after backend auth completes but before RLS SET.
func InitSchema(fe *pgproto3.Frontend, userID string, schemaPrefix string) error {
	if schemaPrefix == "" {
		schemaPrefix = "sandbox_"
	}
	// Sanitize userID for schema name (only allow alphanumeric + underscore)
	safeID := sanitizeSchemaName(userID)
	schemaName := schemaPrefix + safeID

	// Create schema if not exists
	createSQL := fmt.Sprintf("CREATE SCHEMA IF NOT EXISTS %s", schemaName)
	fe.Send(&pgproto3.Query{String: createSQL})
	if err := drainQuery(fe); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}

	// Set search_path for this connection's session
	setSQL := fmt.Sprintf("SET search_path TO %s, public", schemaName)
	fe.Send(&pgproto3.Query{String: setSQL})
	if err := drainQuery(fe); err != nil {
		return fmt.Errorf("set search_path: %w", err)
	}

	return nil
}

// sanitizeSchemaName removes characters unsafe for SQL identifiers.
func sanitizeSchemaName(s string) string {
	// Only allow alphanumeric characters and underscores
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			return r
		}
		return -1
	}, s)
}

// drainQuery drains responses until ReadyForQuery after a simple query.
func drainQuery(fe *pgproto3.Frontend) error {
	for {
		msg, err := fe.Receive()
		if err != nil {
			return err
		}
		switch msg.(type) {
		case *pgproto3.ReadyForQuery:
			return nil
		case *pgproto3.ErrorResponse:
			return fmt.Errorf("pg: %s", msg.(*pgproto3.ErrorResponse).Message)
		}
	}
}
