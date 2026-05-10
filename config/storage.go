package config

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	"github.com/opencode-proxy/shared"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// PGStorage loads configuration from a PostgreSQL remote_config table.
type PGStorage struct {
	db *sql.DB
}

// NewPGStorage opens a PostgreSQL connection pool and verifies it with a ping.
// dbURL must be a valid PostgreSQL connection string accepted by pgx.
func NewPGStorage(dbURL string) (*PGStorage, error) {
	db, err := sql.Open("pgx", dbURL)
	if err != nil {
		return nil, fmt.Errorf("pg open: %w", err)
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("pg ping: %w", err)
	}
	return &PGStorage{db: db}, nil
}

// Get retrieves the JSONB config bytes for the given user and organisation.
// When no matching row is found it returns (nil, nil).
func (s *PGStorage) Get(userID, orgID string) ([]byte, error) {
	var config []byte
	err := s.db.QueryRow(
		"SELECT config FROM remote_config WHERE user_id = $1 AND (org_id = $2 OR org_id IS NULL AND $2 = '')",
		userID, orgID,
	).Scan(&config)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return config, nil
}

// FileStorage loads configuration from JSON files on disk.
type FileStorage struct {
	dir string
}

// NewFileStorage returns a FileStorage that reads from the given directory.
func NewFileStorage(dir string) *FileStorage {
	return &FileStorage{dir: dir}
}

// Get reads the file <dir>/<userID>.json and returns its raw bytes.
// When the file does not exist it returns (nil, nil).
func (s *FileStorage) Get(userID, orgID string) ([]byte, error) {
	path := filepath.Join(s.dir, userID+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return data, nil
}

// FallbackStorage chains two ConfigStorage implementations, trying the
// primary store first and falling back to the secondary.
type FallbackStorage struct {
	primary   shared.ConfigStorage
	secondary shared.ConfigStorage
}

// NewFallbackStorage creates a composite storage that queries primary first.
func NewFallbackStorage(primary, secondary shared.ConfigStorage) *FallbackStorage {
	return &FallbackStorage{primary: primary, secondary: secondary}
}

// Get tries the primary store. If the primary succeeds and returns non-nil
// data the result is returned immediately. If the primary returns (nil, nil)
// (not-found) the call falls through to the secondary store.
func (f *FallbackStorage) Get(userID, orgID string) ([]byte, error) {
	data, err := f.primary.Get(userID, orgID)
	if err != nil {
		return nil, err
	}
	if data != nil {
		return data, nil
	}
	return f.secondary.Get(userID, orgID)
}
