package executor

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mcjac1024/awc/internal/harness"
)

func writeTaskPackage(t *testing.T, entries map[string][]byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "package.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(file)
	for name, body := range entries {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// Binary deliverables from another teammate cannot be prompt text, but they must not fail the task.
func TestBinaryTeammateArtifactIsOmittedNotRejected(t *testing.T) {
	pkg := writeTaskPackage(t, map[string][]byte{
		"workitem.md": []byte("# task\n"),
		"teammates/前后端全栈开发/artifacts/deliverables/chart.png": {0x89, 'P', 'N', 'G', 0x00, 0xff},
	})
	text, err := packageText(pkg, true, &harness.Request{})
	if err != nil {
		t.Fatalf("binary teammate artifact rejected: %v", err)
	}
	if !strings.Contains(text, "Binary attachment omitted") {
		t.Fatalf("omission not reported: %q", text)
	}
	if strings.Contains(text, "# task") == false {
		t.Fatalf("work item text lost: %q", text)
	}
}

func TestBinaryPromptFileStillFails(t *testing.T) {
	pkg := writeTaskPackage(t, map[string][]byte{
		"workitem.md": {0x00, 0x01, 0x02},
	})
	if _, err := packageText(pkg, true, &harness.Request{}); err == nil {
		t.Fatal("binary workitem.md accepted")
	}
}
