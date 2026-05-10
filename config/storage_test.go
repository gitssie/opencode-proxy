package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileStorageGet(t *testing.T) {
	dir := t.TempDir()

	// Write a config file for user "user1"
	data := []byte(`{"model":"test-model","temperature":0.7}`)
	err := os.WriteFile(filepath.Join(dir, "user1.json"), data, 0644)
	if err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	fs := NewFileStorage(dir)
	result, err := fs.Get("user1", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(result) != string(data) {
		t.Errorf("expected %q, got %q", string(data), string(result))
	}
}

func TestFileStorageNotFound(t *testing.T) {
	dir := t.TempDir()
	fs := NewFileStorage(dir)

	result, err := fs.Get("nonexistent", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != nil {
		t.Errorf("expected nil result, got %v", result)
	}
}

func TestFileStorageWithOrgID(t *testing.T) {
	dir := t.TempDir()

	data := []byte(`{"model":"org-model"}`)
	err := os.WriteFile(filepath.Join(dir, "user2.json"), data, 0644)
	if err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	fs := NewFileStorage(dir)
	result, err := fs.Get("user2", "org1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(result) != string(data) {
		t.Errorf("expected %q, got %q", string(data), string(result))
	}
}

func TestFileStorageGetEmptyFile(t *testing.T) {
	dir := t.TempDir()

	err := os.WriteFile(filepath.Join(dir, "empty.json"), []byte{}, 0644)
	if err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	fs := NewFileStorage(dir)
	result, err := fs.Get("empty", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 0 {
		t.Errorf("expected empty result, got %v", result)
	}
}
