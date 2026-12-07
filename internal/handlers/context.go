package handlers

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/openpaw/openpaw/internal/database"
	"github.com/openpaw/openpaw/internal/models"
)

const maxUploadSize = 10 << 20 // 10MB

type ContextHandler struct {
	db      *database.DB
	dataDir string
}

func NewContextHandler(db *database.DB, dataDir string) *ContextHandler {
	return &ContextHandler{db: db, dataDir: dataDir}
}

func (h *ContextHandler) attachmentsDir() string {
	return filepath.Join(h.dataDir, "chat-attachments")
}

// --- Tree ---

type TreeNode struct {
	models.ContextFolder
	Children []TreeNode           `json:"children"`
	Files    []models.ContextFile `json:"files"`
}

// --- Folders ---

// --- Files ---

// --- About You ---

// --- Chat Attachments ---

func (h *ContextHandler) UploadChatAttachment(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(maxUploadSize); err != nil {
		writeError(w, http.StatusBadRequest, "file too large (max 10MB)")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file is required")
		return
	}
	defer file.Close()

	messageID := r.FormValue("message_id")
	if messageID == "" {
		writeError(w, http.StatusBadRequest, "message_id is required")
		return
	}

	if err := os.MkdirAll(h.attachmentsDir(), 0755); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create attachments directory")
		return
	}

	ext := filepath.Ext(header.Filename)
	diskFilename := uuid.New().String() + ext
	diskPath := filepath.Join(h.attachmentsDir(), diskFilename)

	dst, err := os.Create(diskPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create file")
		return
	}
	defer dst.Close()

	written, err := io.Copy(dst, file)
	if err != nil {
		os.Remove(diskPath)
		writeError(w, http.StatusInternalServerError, "failed to write file")
		return
	}

	mimeType := detectMimeType(header.Filename, header.Header.Get("Content-Type"))

	id := uuid.New().String()
	now := time.Now().UTC()

	_, err = h.db.Exec(
		"INSERT INTO chat_attachments (id, message_id, filename, original_name, mime_type, size_bytes, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		id, messageID, diskFilename, header.Filename, mimeType, written, now,
	)
	if err != nil {
		os.Remove(diskPath)
		writeError(w, http.StatusInternalServerError, "failed to save attachment record")
		return
	}

	writeJSON(w, http.StatusCreated, models.ChatAttachment{
		ID:           id,
		MessageID:    messageID,
		Filename:     diskFilename,
		OriginalName: header.Filename,
		MimeType:     mimeType,
		SizeBytes:    written,
		CreatedAt:    now,
	})
}

func (h *ContextHandler) ServeChatAttachment(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	var filename, mimeType string
	err := h.db.QueryRow("SELECT filename, mime_type FROM chat_attachments WHERE id = ?", id).Scan(&filename, &mimeType)
	if err != nil {
		writeError(w, http.StatusNotFound, "attachment not found")
		return
	}

	diskPath := filepath.Join(h.attachmentsDir(), filepath.Base(filename))
	w.Header().Set("Content-Type", mimeType)
	http.ServeFile(w, r, diskPath)
}

// --- About You for Chat Injection ---

// --- Helpers ---

func detectMimeType(filename, contentType string) string {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".md", ".markdown":
		return "text/markdown"
	case ".txt":
		return "text/plain"
	case ".json":
		return "application/json"
	case ".csv":
		return "text/csv"
	case ".html", ".htm":
		return "text/html"
	case ".xml":
		return "application/xml"
	case ".js":
		return "application/javascript"
	case ".ts":
		return "text/typescript"
	case ".go":
		return "text/x-go"
	case ".py":
		return "text/x-python"
	case ".rs":
		return "text/x-rust"
	case ".yaml", ".yml":
		return "text/yaml"
	case ".toml":
		return "text/toml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".pdf":
		return "application/pdf"
	}
	if contentType != "" && contentType != "application/octet-stream" {
		return contentType
	}
	return "text/plain"
}

// pastedImagesDir holds images pasted into the composer. Kept separate from
// chat-attachments because these are written before a message exists — there is
// no message_id to attach them to yet — and because agents are handed real
// filesystem paths into this directory.
func (h *ContextHandler) pastedImagesDir() string {
	return filepath.Join(h.dataDir, "pasted-images")
}

// UploadPastedImage stores an image pasted into the chat composer and returns
// both a URL for display and its absolute path on disk.
//
// The path is the point: every provider can then see the image the same way.
// Every engine is a local CLI that reads files from disk, so a path works for
// all of them.
func (h *ContextHandler) UploadPastedImage(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(maxUploadSize); err != nil {
		writeError(w, http.StatusBadRequest, "image too large (max 10MB)")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file is required")
		return
	}
	defer file.Close()

	mimeType := detectMimeType(header.Filename, header.Header.Get("Content-Type"))
	if !strings.HasPrefix(mimeType, "image/") {
		writeError(w, http.StatusBadRequest, "only images can be pasted")
		return
	}

	if err := os.MkdirAll(h.pastedImagesDir(), 0755); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create image directory")
		return
	}

	// Clipboard images arrive as "image.png" or with no name at all, so the
	// stored name is generated and the extension derived from the MIME type.
	ext := filepath.Ext(header.Filename)
	if ext == "" {
		ext = extensionForImageMime(mimeType)
	}
	id := uuid.New().String()
	diskPath := filepath.Join(h.pastedImagesDir(), id+ext)

	dst, err := os.Create(diskPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create file")
		return
	}
	defer dst.Close()

	written, err := io.Copy(dst, file)
	if err != nil {
		os.Remove(diskPath)
		writeError(w, http.StatusInternalServerError, "failed to write image")
		return
	}

	name := header.Filename
	if name == "" {
		name = "pasted" + ext
	}

	h.db.LogAudit("user", "image_pasted", "user", "image", id,
		fmt.Sprintf("%s (%d bytes)", name, written))

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"id":         id,
		"name":       name,
		"path":       diskPath,
		"url":        "/api/v1/local-image?path=" + url.QueryEscape(diskPath),
		"mime_type":  mimeType,
		"size_bytes": written,
	})
}

func extensionForImageMime(mime string) string {
	switch mime {
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "image/svg+xml":
		return ".svg"
	default:
		return ".png"
	}
}

// ServeLocalImage shows an image file from disk in the chat: pasted images,
// generated images, and pictures an agent saved in a workspace. Only image
// files inside the data folder are served.
func (h *ContextHandler) ServeLocalImage(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	switch strings.ToLower(filepath.Ext(p)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
	default:
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	abs, _ := filepath.Abs(h.dataDir)
	root, err1 := filepath.EvalSymlinks(abs)
	resolved, err2 := filepath.EvalSymlinks(p)
	if err1 != nil || err2 != nil || !filepath.IsAbs(p) || !strings.HasPrefix(resolved, root+string(os.PathSeparator)) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if strings.HasSuffix(strings.ToLower(resolved), ".svg") {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	}
	http.ServeFile(w, r, resolved)
}
