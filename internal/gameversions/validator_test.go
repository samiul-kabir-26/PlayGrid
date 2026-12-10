package gameversions

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testManifest = `{"manifestVersion":1,"gameId":"test-game","version":"1.0.0","name":"Test Game","entry":"index.html","orientation":"landscape","integrationSdk":"1","capabilities":["score"]}`

type entry struct {
	name string
	body string
	mode os.FileMode
}

func writeZip(t *testing.T, entries []entry) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bundle.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func defaultLimits() Limits {
	return Limits{MaxExtractBytes: 10 << 20, MaxEntries: 100, MaxCompression: 250}
}

func TestValidateBundleAcceptsValidArchive(t *testing.T) {
	path := writeZip(t, []entry{
		{"game-manifest.json", testManifest, 0},
		{"index.html", "<html><body>hi</body></html>", 0},
		{"assets/game.js", "console.log('hi')", 0},
	})
	v, err := ValidateBundle(path, defaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if !v.Valid() {
		t.Fatalf("expected valid, got %v", v.Errors)
	}
	if v.EntryPath != "index.html" || v.Manifest.GameID != "test-game" {
		t.Fatalf("unexpected validation: %+v", v)
	}
}

func TestValidateBundleRejectsDangerousArchives(t *testing.T) {
	cases := map[string][]entry{
		"missing manifest": {
			{"index.html", "hi", 0},
		},
		"entry missing": {
			{"game-manifest.json", testManifest, 0},
			{"other.html", "hi", 0},
		},
		"path traversal": {
			{"game-manifest.json", testManifest, 0},
			{"index.html", "hi", 0},
			{"../evil.js", "alert(1)", 0},
		},
		"absolute path": {
			{"game-manifest.json", testManifest, 0},
			{"index.html", "hi", 0},
			{"/etc/passwd.js", "x", 0},
		},
		"executable file": {
			{"game-manifest.json", testManifest, 0},
			{"index.html", "hi", 0},
			{"payload.exe", "MZ", 0},
		},
		"symlink": {
			{"game-manifest.json", testManifest, 0},
			{"index.html", "hi", 0},
			{"link.js", "/etc/passwd", os.ModeSymlink | 0o777},
		},
		"invalid manifest": {
			{"game-manifest.json", `{"manifestVersion":1}`, 0},
			{"index.html", "hi", 0},
		},
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			v, err := ValidateBundle(writeZip(t, entries), defaultLimits())
			if err != nil {
				t.Fatalf("unexpected IO error: %v", err)
			}
			if v.Valid() {
				t.Fatalf("expected validation failure for %s", name)
			}
		})
	}
}

func TestValidateBundleEnforcesLimits(t *testing.T) {
	path := writeZip(t, []entry{
		{"game-manifest.json", testManifest, 0},
		{"index.html", strings.Repeat("x", 5000), 0},
	})
	limits := defaultLimits()
	limits.MaxExtractBytes = 1024
	v, err := ValidateBundle(path, limits)
	if err != nil {
		t.Fatal(err)
	}
	if v.Valid() || !strings.Contains(strings.Join(v.Errors, " "), "exceeds") {
		t.Fatalf("expected extract-size failure, got %v", v.Errors)
	}

	limits = defaultLimits()
	limits.MaxEntries = 1
	v, err = ValidateBundle(path, limits)
	if err != nil {
		t.Fatal(err)
	}
	if v.Valid() {
		t.Fatal("expected entry-count failure")
	}
}
