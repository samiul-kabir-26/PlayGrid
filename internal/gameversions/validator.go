package gameversions

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"

	"github.com/example/game-platform/internal/model"
	"github.com/example/game-platform/internal/storage"
)

// Limits bounds a game bundle upload.
type Limits struct {
	MaxExtractBytes int64
	MaxEntries      int
	MaxCompression  uint64
}

// Validation is the outcome of inspecting a game ZIP.
type Validation struct {
	Manifest          *model.Manifest
	EntryPath         string
	Files             []string
	TotalUncompressed uint64
	Errors            []string
}

// Valid reports whether the bundle passed every check.
func (v *Validation) Valid() bool { return len(v.Errors) == 0 && v.Manifest != nil }

func (v *Validation) addError(format string, args ...interface{}) {
	v.Errors = append(v.Errors, fmt.Sprintf(format, args...))
}

var allowedExtensions = map[string]bool{
	".html": true, ".htm": true, ".js": true, ".mjs": true, ".css": true,
	".json": true, ".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
	".webp": true, ".svg": true, ".ico": true, ".mp3": true, ".ogg": true,
	".wav": true, ".m4a": true, ".woff": true, ".woff2": true, ".ttf": true,
	".otf": true, ".glb": true, ".gltf": true, ".bin": true, ".txt": true,
	".wasm": true, ".map": true, ".webmanifest": true,
}

// ValidateBundle inspects an archive without extracting it. It enforces path
// safety, size and decompression-bomb limits, file types, manifest validity,
// and the presence of the declared entry document.
func ValidateBundle(zipPath string, limits Limits) (*Validation, error) {
	v := &Validation{}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("bundle is not a readable ZIP archive: %w", err)
	}
	defer zr.Close()

	if len(zr.File) == 0 {
		v.addError("bundle is empty")
		return v, nil
	}
	if limits.MaxEntries > 0 && len(zr.File) > limits.MaxEntries {
		v.addError("bundle contains %d entries; the limit is %d", len(zr.File), limits.MaxEntries)
		return v, nil
	}

	var total uint64
	seen := map[string]bool{}
	var manifestBody []byte
	fileSet := map[string]bool{}

	for _, f := range zr.File {
		isDir := strings.HasSuffix(f.Name, "/")
		raw := strings.TrimSuffix(f.Name, "/")
		rel, err := storage.CleanRelPath(raw)
		if err != nil {
			v.addError("unsafe path %q: %v", f.Name, err)
			continue
		}
		if seen[rel] {
			v.addError("duplicate path %q", rel)
			continue
		}
		seen[rel] = true

		if f.Mode()&os.ModeSymlink != 0 {
			v.addError("symlinks are not allowed: %q", rel)
			continue
		}
		if isDir {
			continue
		}
		if !f.Mode().IsRegular() {
			v.addError("non-regular file is not allowed: %q", rel)
			continue
		}
		ext := strings.ToLower(path.Ext(rel))
		if !allowedExtensions[ext] {
			v.addError("file type %q is not allowed: %q", ext, rel)
			continue
		}

		total += f.UncompressedSize64
		if limits.MaxExtractBytes > 0 && total > uint64(limits.MaxExtractBytes) {
			v.addError("uncompressed bundle exceeds the %d byte limit", limits.MaxExtractBytes)
			return v, nil
		}
		if limits.MaxCompression > 0 && f.UncompressedSize64 > 10<<20 {
			ratio := f.UncompressedSize64 / max(f.CompressedSize64, 1)
			if ratio > limits.MaxCompression {
				v.addError("suspicious compression ratio for %q", rel)
				return v, nil
			}
		}

		fileSet[rel] = true
		v.Files = append(v.Files, rel)

		if rel == "game-manifest.json" {
			if f.UncompressedSize64 > 64<<10 {
				v.addError("game-manifest.json is too large")
				continue
			}
			rc, err := f.Open()
			if err != nil {
				v.addError("could not read game-manifest.json")
				continue
			}
			manifestBody, err = io.ReadAll(io.LimitReader(rc, 64<<10))
			rc.Close()
			if err != nil {
				v.addError("could not read game-manifest.json")
			}
		}
	}

	sort.Strings(v.Files)
	v.TotalUncompressed = total

	if manifestBody == nil {
		v.addError("game-manifest.json is required at the bundle root")
		return v, nil
	}
	manifest, err := model.ParseManifest(manifestBody)
	if err != nil {
		v.addError("invalid game-manifest.json: %v", err)
		return v, nil
	}
	v.Manifest = manifest
	v.EntryPath = manifest.Entry
	if !fileSet[manifest.Entry] {
		v.addError("entry %q does not exist in the bundle", manifest.Entry)
	}
	if _, err := json.Marshal(manifest); err != nil {
		v.addError("manifest could not be normalized")
	}

	if len(v.Errors) == 0 && v.EntryPath == "" {
		v.addError("entry document is required")
	}
	return v, nil
}

// ErrNoBundle is returned when an upload is empty.
var ErrNoBundle = errors.New("a ZIP bundle file is required")
