package gameversions

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/example/game-platform/internal/auth"
	"github.com/example/game-platform/internal/http/middleware"
	"github.com/example/game-platform/internal/http/response"
	"github.com/example/game-platform/internal/model"
	"github.com/example/game-platform/internal/storage"
)

type Handler struct {
	svc            *Service
	repo           *Repository
	store          storage.Store
	maxUpload      int64
	platformOrigin string
}

func NewHandler(svc *Service, repo *Repository, store storage.Store, maxUpload int64, platformOrigin string) *Handler {
	return &Handler{svc: svc, repo: repo, store: store, maxUpload: maxUpload, platformOrigin: platformOrigin}
}

func (h *Handler) Upload(w http.ResponseWriter, r *http.Request) {
	gameID, ok := uuidParam(w, r, "gameId")
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, h.maxUpload+(2<<20))
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid_upload", "expected a multipart upload with a 'bundle' file", nil)
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, header, err := r.FormFile("bundle")
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid_upload", "a ZIP file named 'bundle' is required", nil)
		return
	}
	defer file.Close()
	if !strings.HasSuffix(strings.ToLower(header.Filename), ".zip") {
		response.Error(w, http.StatusBadRequest, "invalid_upload", "the bundle must be a .zip archive", nil)
		return
	}

	tmp, err := os.CreateTemp("", "game-bundle-*.zip")
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "internal_error", "could not store upload", nil)
		return
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	defer tmp.Close()

	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(file, h.maxUpload+1))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid_upload", "could not read uploaded file", nil)
		return
	}
	if written > h.maxUpload {
		response.Error(w, http.StatusRequestEntityTooLarge, "upload_too_large",
			fmt.Sprintf("the bundle exceeds the %d byte limit", h.maxUpload), nil)
		return
	}
	if written == 0 {
		response.Error(w, http.StatusBadRequest, "invalid_upload", "the uploaded archive is empty", nil)
		return
	}

	v, err := h.svc.Upload(r.Context(), auth.CurrentUser(r.Context()), gameID,
		tmpPath, written, hex.EncodeToString(hasher.Sum(nil)), middleware.ClientIP(r))
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.JSON(w, http.StatusCreated, v)
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	gameID, ok := uuidParam(w, r, "gameId")
	if !ok {
		return
	}
	versions, err := h.svc.ListVersions(r.Context(), gameID)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "internal_error", "could not load versions", nil)
		return
	}
	response.JSON(w, http.StatusOK, map[string]interface{}{"items": versions})
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := uuidParam(w, r, "versionId")
	if !ok {
		return
	}
	v, err := h.svc.GetVersion(r.Context(), id)
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.JSON(w, http.StatusOK, v)
}

func (h *Handler) Validate(w http.ResponseWriter, r *http.Request) {
	gameID, ok := uuidParam(w, r, "gameId")
	if !ok {
		return
	}
	v, err := h.svc.ValidateLatest(r.Context(), auth.CurrentUser(r.Context()), gameID, middleware.ClientIP(r))
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.JSON(w, http.StatusOK, v)
}

// ServeAsset serves an immutable file from a validated game version. Bundle
// UUIDs are unguessable; authorization for gameplay lives in game sessions.
func (h *Handler) ServeAsset(w http.ResponseWriter, r *http.Request) {
	gameID, ok := uuidParam(w, r, "gameID")
	if !ok {
		return
	}
	versionID, ok := uuidParam(w, r, "versionID")
	if !ok {
		return
	}
	rel := strings.TrimPrefix(chi.URLParam(r, "*"), "/")
	if rel == "" {
		response.Error(w, http.StatusNotFound, "not_found", "file not found", nil)
		return
	}
	v, err := h.repo.ByID(r.Context(), versionID)
	if err != nil || v.GameID != gameID || v.Status != model.VersionReady {
		response.Error(w, http.StatusNotFound, "not_found", "file not found", nil)
		return
	}
	f, modTime, err := h.store.Open(r.Context(), v.StoragePrefix, rel)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			response.Error(w, http.StatusNotFound, "not_found", "file not found", nil)
			return
		}
		response.Error(w, http.StatusBadRequest, "invalid_path", "invalid file path", nil)
		return
	}
	defer f.Close()

	ext := strings.ToLower(path.Ext(rel))
	ctype := assetContentType(ext)
	if ctype != "" {
		w.Header().Set("Content-Type", ctype)
	}
	// Games are embedded in the platform's sandboxed iframe on a separate
	// path; SAMEORIGIN framing is intended here.
	w.Header().Del("X-Frame-Options")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Game bundles are public static content. CORS permits ES-module loading
	// from a sandboxed iframe with an opaque origin.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
	if ext == ".html" || ext == ".htm" {
		frameAncestors := "'self'"
		if h.platformOrigin != "" {
			frameAncestors += " " + h.platformOrigin
		}
		w.Header().Set("Content-Security-Policy", "frame-ancestors "+frameAncestors)
	}
	http.ServeContent(w, r, path.Base(rel), modTime, f)
}

func assetContentType(ext string) string {
	switch ext {
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".wasm":
		return "application/wasm"
	case ".glb":
		return "model/gltf-binary"
	case ".gltf":
		return "model/gltf+json"
	case ".json", ".webmanifest":
		return "application/json"
	case ".svg":
		return "image/svg+xml"
	default:
		return mime.TypeByExtension(ext)
	}
}

func (h *Handler) writeError(w http.ResponseWriter, err error) {
	var bundleErr *BundleError
	switch {
	case errors.As(err, &bundleErr):
		response.Error(w, http.StatusUnprocessableEntity, "bundle_invalid", "the game bundle failed validation", bundleErr.Errors)
	case errors.Is(err, ErrVersionTaken):
		response.Error(w, http.StatusConflict, "version_exists", err.Error(), nil)
	case errors.Is(err, ErrNotAllowed):
		response.Error(w, http.StatusConflict, "invalid_state", err.Error(), nil)
	case errors.Is(err, ErrNotFound):
		response.Error(w, http.StatusNotFound, "not_found", "game version not found", nil)
	default:
		response.Error(w, http.StatusInternalServerError, "internal_error", "the request could not be completed", nil)
	}
}

func uuidParam(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid_id", "invalid identifier", nil)
		return uuid.Nil, false
	}
	return id, true
}
