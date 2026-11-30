// File metadata (manifest mirror):
// Purpose: Document handlers: upload, material selection, original and derived preview serving, reparse, and DOCX preview conversion.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"contractaudit/internal/documentservice"
	"contractaudit/internal/fault"
	"contractaudit/internal/store"
)

func (h *handler) upload(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 33<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		if strings.Contains(err.Error(), "too large") || errors.Is(err, io.ErrUnexpectedEOF) {
			writeErr(w, fault.TooLarge("上传请求超过 33 MiB"))
			return
		}
		writeErr(w, fault.Invalid("材料上传格式不正确"))
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, fault.Invalid("缺少文件"))
		return
	}
	defer file.Close()
	if header.Size > 32<<20 {
		writeErr(w, fault.TooLarge("文件超过 32 MiB"))
		return
	}
	// The multipart parser has already measured the part, so keep a single
	// exact-size copy for the existing immutable object upload contract.
	body := make([]byte, int(header.Size))
	if _, err := io.ReadFull(file, body); err != nil {
		writeErr(w, err)
		return
	}
	media := http.DetectContentType(body)
	caseID := r.PathValue("caseID")
	var result store.DocumentUploadResult
	err = documentservice.WithPublicParse(r.Context(), func(ctx context.Context) (string, error) {
		return h.store.DocumentUploadKind(ctx, user, caseID, header.Filename, media)
	}, func(ctx context.Context) error {
		var err error
		options := store.MaterialUploadOptions{Intent: r.FormValue("intent"), MaterialID: r.FormValue("material_id"), ReplacesDocumentID: r.FormValue("replaces_document_id"), Purpose: r.FormValue("purpose"), IdempotencyKey: r.Header.Get("Idempotency-Key")}
		result, err = h.store.UploadMaterial(ctx, user, caseID, r.FormValue("role"), header.Filename, media, body, options)
		return err
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	status := http.StatusCreated
	if result.Replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, result)
}

func (h *handler) confirmMaterialSelection(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	var body store.MaterialSelectionInput
	if err := readJSON(w, r, &body); err != nil {
		writeErr(w, err)
		return
	}
	if err := h.store.ConfirmMaterialSelection(r.Context(), user, r.PathValue("caseID"), body.Version, body.DocumentIDs); err != nil {
		writeErr(w, err)
		return
	}
	detail, err := h.store.GetCase(user, r.PathValue("caseID"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail.MaterialSelection)
}

func (h *handler) original(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	doc, body, err := h.store.Original(user, r.PathValue("caseID"), r.PathValue("docID"))
	if err != nil {
		writeErr(w, err)
		return
	}
	// Only passive formats may render inline on the authenticated API origin.
	// In particular, a caller-supplied text/html or image/svg+xml must not execute.
	media, inline := originalMedia(doc.MediaType)
	w.Header().Set("Content-Type", media)
	disposition := "attachment"
	if inline {
		disposition = "inline"
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": doc.Filename}))
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// documentDerivedPreview converts a DOCX original to a read-only PDF preview
// inside a server-managed temporary directory. The original bytes are never
// changed and the response carries the original SHA-256 plus conversion ref.

// documentDerivedPreview converts a DOCX original to a read-only PDF preview
// inside a server-managed temporary directory. The original bytes are never
// changed and the response carries the original SHA-256 plus conversion ref.
func (h *handler) documentDerivedPreview(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	doc, body, err := h.store.Original(user, r.PathValue("caseID"), r.PathValue("docID"))
	if err != nil {
		writeErr(w, err)
		return
	}
	if !strings.EqualFold(filepath.Ext(doc.Filename), ".docx") {
		writeErr(w, fault.Invalid("仅 DOCX 原件支持派生版式预览"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	pdf, err := convertDOCXPreview(ctx, body, doc.Filename)
	if err != nil {
		writeErr(w, err)
		return
	}
	sourceDigest := sha256Bytes(body)
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": strings.TrimSuffix(doc.Filename, filepath.Ext(doc.Filename)) + ".pdf"}))
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Derived-From-SHA256", sourceDigest)
	w.Header().Set("X-Derived-Conversion", docxConverterRef())
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pdf)
}

func sha256Bytes(value []byte) string {
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:])
}

func docxConverterRef() string {
	if ref := strings.TrimSpace(os.Getenv("DOCX_PREVIEW_CONVERTER_REF")); ref != "" {
		return ref
	}
	return "libreoffice-local"
}

func convertDOCXPreview(ctx context.Context, source []byte, filename string) ([]byte, error) {
	binary := strings.TrimSpace(os.Getenv("DOCX_PREVIEW_CONVERTER"))
	if binary == "" {
		binary = "libreoffice"
	}
	if _, err := exec.LookPath(binary); err != nil {
		return nil, fault.New(503, "docx_preview_unavailable", "DOCX 版式预览需要受控转换服务，请使用文字原文或下载原件")
	}
	tmp, err := os.MkdirTemp("", "caw-docx-preview-*")
	if err != nil {
		return nil, fault.New(503, "docx_preview_unavailable", "DOCX 版式预览暂时不可用，请使用文字原文或下载原件")
	}
	defer os.RemoveAll(tmp)
	input := filepath.Join(tmp, "source.docx")
	if err := os.WriteFile(input, source, 0o600); err != nil {
		return nil, fault.New(503, "docx_preview_unavailable", "DOCX 版式预览暂时不可用，请使用文字原文或下载原件")
	}
	profile := filepath.ToSlash(filepath.Join(tmp, "profile"))
	cmd := exec.CommandContext(ctx, binary, "-env:UserInstallation=file://"+profile, "--headless", "--norestore", "--invisible", "--nodefault", "--nolockcheck", "--convert-to", "pdf", "--outdir", tmp, input)
	cmd.Env = append(os.Environ(), "HOME="+tmp, "TMPDIR="+tmp, "SAL_USE_VCLPLUGIN=svp")
	if output, err := cmd.CombinedOutput(); err != nil {
		log.Printf("docx preview conversion failed for %s: %v (%s)", filename, err, strings.TrimSpace(string(output)))
		return nil, fault.New(503, "docx_preview_failed", "DOCX 版式转换失败，请使用文字原文或下载原件")
	}
	pdf, err := os.ReadFile(strings.TrimSuffix(input, ".docx") + ".pdf")
	if err != nil || len(pdf) == 0 || len(pdf) > 64<<20 {
		return nil, fault.New(503, "docx_preview_failed", "DOCX 版式转换结果不可用，请使用文字原文或下载原件")
	}
	return pdf, nil
}

func originalMedia(raw string) (string, bool) {
	media, _, err := mime.ParseMediaType(raw)
	if err != nil {
		return "application/octet-stream", false
	}
	switch strings.ToLower(media) {
	case "text/plain":
		return "text/plain; charset=utf-8", true
	case "image/png", "image/jpeg":
		return strings.ToLower(media), true
	default:
		return "application/octet-stream", false
	}
}

func (h *handler) reparse(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	var body struct{}
	if err := readJSON(w, r, &body); err != nil {
		writeErr(w, err)
		return
	}
	caseID, docID := r.PathValue("caseID"), r.PathValue("docID")
	err := documentservice.WithPublicParse(r.Context(), func(ctx context.Context) (string, error) {
		return h.store.DocumentParseKindContext(ctx, user, caseID, docID)
	}, func(ctx context.Context) error {
		return h.store.Reparse(ctx, user, caseID, docID)
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": docID})
}
