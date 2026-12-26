package executor

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestAuthorOfFallsBackToTheSharedExecutorIdentity(t *testing.T) {
	name, mail := authorOf(context.Background())
	if name != "AutoWonder" || mail != "executor@localhost" {
		t.Fatalf("default identity = %q <%s>", name, mail)
	}
}

func TestWithAuthorCarriesTheEmployeeNameAndSanitizesIt(t *testing.T) {
	ctx := withAuthor(context.Background(), "  前端 全栈开发 <oops>\n", "agent-1@autowonder.local")
	name, mail := authorOf(ctx)
	if name != "前端 全栈开发 oops" {
		t.Fatalf("name = %q", name)
	}
	if mail != "agent-1@autowonder.local" {
		t.Fatalf("mail = %q", mail)
	}
	if other, _ := authorOf(context.Background()); other != "AutoWonder" {
		t.Fatal("identity leaked between contexts")
	}
}

func TestPackageAuthorReadsTheStampedAgentName(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "package.zip")
	f, err := os.Create(pkg)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	w, err := z.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write([]byte(`{"agentId":"10057","agentName":"前后端全栈开发"}`)); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()

	name, mail := packageAuthor(pkg)
	if name != "前后端全栈开发" || mail != "agent-10057@autowonder.local" {
		t.Fatalf("author = %q <%s>", name, mail)
	}
}

func TestPackageAuthorWithoutAnAgentNameKeepsTheSharedIdentity(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "package.zip")
	f, _ := os.Create(pkg)
	z := zip.NewWriter(f)
	w, _ := z.Create("manifest.json")
	_, _ = w.Write([]byte(`{"agentId":"1"}`))
	_ = z.Close()
	f.Close()

	if name, _ := packageAuthor(pkg); name != "" {
		t.Fatalf("name = %q, want empty so the caller keeps the default", name)
	}
}
