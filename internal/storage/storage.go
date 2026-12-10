package storage

import (
	"context"
	"errors"
	"io"
	"path"
	"strings"
	"time"
)

// ErrNotFound is returned when a stored bundle or file does not exist.
var ErrNotFound = errors.New("game bundle not found")

// Store abstracts immutable game bundle storage. Local disk is used for the
// MVP; an S3-compatible driver can implement the same interface.
type Store interface {
	// Install extracts an already validated ZIP bundle into an immutable
	// prefix, replacing any previous content at that prefix.
	Install(ctx context.Context, prefix, zipPath string) error
	// Open serves one file from a bundle.
	Open(ctx context.Context, prefix, rel string) (io.ReadSeekCloser, time.Time, error)
	// Exists reports whether a bundle prefix is present.
	Exists(ctx context.Context, prefix string) bool
	// Remove deletes a bundle prefix.
	Remove(ctx context.Context, prefix string) error
}

// CleanRelPath validates a bundle-relative path and returns it in slash form.
// It rejects absolute paths, parent traversal, backslashes, NUL bytes and any
// empty or "." segments.
func CleanRelPath(p string) (string, error) {
	if p == "" || len(p) > 512 || strings.ContainsRune(p, 0) {
		return "", errors.New("invalid path")
	}
	if strings.Contains(p, "\\") {
		return "", errors.New("backslashes are not allowed in bundle paths")
	}
	if strings.HasPrefix(p, "/") {
		return "", errors.New("absolute paths are not allowed in bundles")
	}
	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("path escapes the bundle root")
	}
	if clean != p {
		return "", errors.New("path is not normalized")
	}
	for _, seg := range strings.Split(clean, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", errors.New("invalid path segment")
		}
	}
	return clean, nil
}
