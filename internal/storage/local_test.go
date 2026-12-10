package storage

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestCleanRelPath(t *testing.T) {
	good := []string{"index.html", "assets/app.js", "a/b/c.css"}
	for _, p := range good {
		if _, err := CleanRelPath(p); err != nil {
			t.Fatalf("%q should be valid: %v", p, err)
		}
	}
	bad := []string{"", "../index.html", "/etc/passwd", `assets\app.js`, "a/../../b", "a//b", "a/./b"}
	for _, p := range bad {
		if _, err := CleanRelPath(p); err == nil {
			t.Fatalf("%q should be rejected", p)
		}
	}
}

func makeZip(t *testing.T, names ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "b.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, name := range names {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("content of " + name))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLocalStoreInstallAndOpen(t *testing.T) {
	store, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Install(context.Background(), "game/version", makeZip(t, "index.html", "assets/app.js")); err != nil {
		t.Fatal(err)
	}
	rc, _, err := store.Open(context.Background(), "game/version", "assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	body, _ := io.ReadAll(rc)
	if string(body) != "content of assets/app.js" {
		t.Fatalf("unexpected content %q", body)
	}
	if _, _, err := store.Open(context.Background(), "game/version", "../other"); err == nil {
		t.Fatal("expected traversal to be rejected")
	}
	if !store.Exists(context.Background(), "game/version") {
		t.Fatal("expected bundle to exist")
	}
}

func TestLocalStoreRejectsUnsafeZipEntry(t *testing.T) {
	store, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Install(context.Background(), "game/version", makeZip(t, "../escape.txt")); err == nil {
		t.Fatal("expected install to reject unsafe entry")
	}
}
