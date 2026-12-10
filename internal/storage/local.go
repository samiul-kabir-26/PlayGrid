package storage

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// LocalStore keeps bundles on a local filesystem directory.
type LocalStore struct {
	root string
}

func NewLocalStore(root string) (*LocalStore, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve storage root: %w", err)
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, fmt.Errorf("create storage root: %w", err)
	}
	return &LocalStore{root: abs}, nil
}

func (s *LocalStore) prefixPath(prefix string) (string, error) {
	if prefix == "" || strings.Contains(prefix, "..") || strings.ContainsAny(prefix, "\\\x00") {
		return "", errors.New("invalid storage prefix")
	}
	cleaned := filepath.Clean(filepath.Join(s.root, filepath.FromSlash(prefix)))
	rel, err := filepath.Rel(s.root, cleaned)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", errors.New("storage prefix escapes root")
	}
	return cleaned, nil
}

func (s *LocalStore) Install(ctx context.Context, prefix, zipPath string) error {
	target, err := s.prefixPath(prefix)
	if err != nil {
		return err
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open bundle zip: %w", err)
	}
	defer zr.Close()

	// Extract into a sibling temp dir, then swap so a failed install never
	// leaves a half-written bundle visible.
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return fmt.Errorf("create bundle parent: %w", err)
	}
	tmp, err := os.MkdirTemp(filepath.Dir(target), ".install-*")
	if err != nil {
		return fmt.Errorf("create staging dir: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(tmp)
		}
	}()

	for _, f := range zr.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := CleanRelPath(strings.TrimSuffix(f.Name, "/"))
		if err != nil {
			return fmt.Errorf("unsafe bundle entry %q: %w", f.Name, err)
		}
		dest := filepath.Join(tmp, filepath.FromSlash(rel))
		if strings.HasSuffix(f.Name, "/") {
			if err := os.MkdirAll(dest, 0o750); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o750); err != nil {
			return err
		}
		if err := writeZipFile(f, dest); err != nil {
			return err
		}
	}

	if err := os.RemoveAll(target); err != nil {
		return fmt.Errorf("replace bundle: %w", err)
	}
	if err := os.Rename(tmp, target); err != nil {
		return fmt.Errorf("publish bundle: %w", err)
	}
	cleanup = false
	return nil
}

func writeZipFile(f *zip.File, dest string) error {
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("open zip entry %q: %w", f.Name, err)
	}
	defer rc.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, rc); err != nil {
		out.Close()
		return fmt.Errorf("write zip entry %q: %w", f.Name, err)
	}
	return out.Close()
}

func (s *LocalStore) Open(ctx context.Context, prefix, rel string) (io.ReadSeekCloser, time.Time, error) {
	base, err := s.prefixPath(prefix)
	if err != nil {
		return nil, time.Time{}, err
	}
	clean, err := CleanRelPath(rel)
	if err != nil {
		return nil, time.Time{}, err
	}
	full := filepath.Join(base, filepath.FromSlash(clean))
	within, err := filepath.Rel(base, full)
	if err != nil || strings.HasPrefix(within, "..") {
		return nil, time.Time{}, errors.New("path escapes bundle")
	}
	f, err := os.Open(full)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, time.Time{}, ErrNotFound
		}
		return nil, time.Time{}, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, time.Time{}, err
	}
	if !info.Mode().IsRegular() {
		f.Close()
		return nil, time.Time{}, ErrNotFound
	}
	return f, info.ModTime(), nil
}

func (s *LocalStore) Exists(ctx context.Context, prefix string) bool {
	p, err := s.prefixPath(prefix)
	if err != nil {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func (s *LocalStore) Remove(ctx context.Context, prefix string) error {
	p, err := s.prefixPath(prefix)
	if err != nil {
		return err
	}
	return os.RemoveAll(p)
}
