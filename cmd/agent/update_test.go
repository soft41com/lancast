package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestVerifyExecutableHeader(t *testing.T) {
	dir := t.TempDir()

	badPath := filepath.Join(dir, "bad.bin")
	if err := os.WriteFile(badPath, []byte("NOT_AN_EXECUTABLE"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifyExecutableHeader(badPath); err == nil {
		t.Fatalf("expected error for invalid executable header, got nil")
	}

	goodPath := filepath.Join(dir, "good.bin")
	var hdr []byte
	if runtime.GOOS == "windows" {
		hdr = []byte{'M', 'Z', 0x90, 0x00, 0x03, 0x00}
	} else {
		hdr = []byte{0x7f, 'E', 'L', 'F', 0x02, 0x01}
	}
	if err := os.WriteFile(goodPath, hdr, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifyExecutableHeader(goodPath); err != nil {
		t.Fatalf("expected valid executable header to pass, got: %v", err)
	}
}

func TestApplyBinarySwap(t *testing.T) {
	dir := t.TempDir()
	currentPath := filepath.Join(dir, "agent.exe")
	newPath := filepath.Join(dir, "agent.exe.update.tmp")

	if err := os.WriteFile(currentPath, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newPath, []byte("new-binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := applyBinarySwap(currentPath, newPath); err != nil {
		t.Fatalf("applyBinarySwap failed: %v", err)
	}

	got, err := os.ReadFile(currentPath)
	if err != nil {
		t.Fatalf("failed reading swapped binary: %v", err)
	}
	if string(got) != "new-binary" {
		t.Fatalf("expected 'new-binary', got %q", string(got))
	}
	if _, err := os.Stat(newPath); !os.IsNotExist(err) {
		t.Fatalf("expected tmp file to be moved, still exists")
	}
}
