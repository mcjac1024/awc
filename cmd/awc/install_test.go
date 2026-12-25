package main

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

// A release archive is untrusted input: only the awc binary may reach disk, so
// a traversal member must not be written anywhere.
func TestExtractReleaseTakesOnlyTheBinary(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "awc-darwin-arm64.tar.gz")
	file, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(file)
	tw := tar.NewWriter(gz)
	for name, body := range map[string]string{
		"awc":            "#!/bin/sh\necho awc\n",
		"../escape.txt":  "should not exist",
		"docs/readme.md": "ignored",
	} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	binary, cleanup, err := extractRelease(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	body, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "#!/bin/sh\necho awc\n" {
		t.Fatalf("wrong binary content: %q", body)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(binary), "escape.txt")); !os.IsNotExist(err) {
		t.Fatalf("archive member escaped the temp dir: %v", err)
	}
}

func TestExtractReleaseRejectsArchiveWithoutBinary(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "empty.tar.gz")
	file, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(file)
	gz.Close()
	file.Close()
	if _, _, err := extractRelease(archive); err == nil {
		t.Fatal("expected an error for an archive with no awc member")
	}
}
