package dataentry

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/httpapi"
)

// maxLogoUploadBytes is the hard cap on the multipart request body. It
// is intentionally larger than httpapi.MaxUserLogoBytes by a generous headroom
// so a logo right at the size cap can still arrive with its multipart
// envelope (boundary lines, Content-Disposition with long UTF-8
// filenames, extra form fields). The precise content check happens
// after parsing, on the file bytes alone — this constant just bounds
// the worst-case memory pressure of a single request.
const maxLogoUploadBytes = httpapi.MaxUserLogoBytes + 16*1024

// handleAPIThemeLogo routes /api/v1/_theme/logo by HTTP method. The logo is
// shared by every principal, so changing or removing it needs
// the settings:edit permission (see [appearanceAPI.refuseSettingsEdit]).
//
//archplan:auth=authz
func (h *appearanceAPI) handleAPIThemeLogo(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.handleAPIGetThemeLogo(w, r)
	case http.MethodPut, http.MethodPost:
		if h.refuseSettingsEdit(w, r, "Changing the logo") {
			return
		}
		h.handleAPIPutThemeLogo(w, r)
	case http.MethodDelete:
		if h.refuseSettingsEdit(w, r, "Removing the logo") {
			return
		}
		h.handleAPIDeleteThemeLogo(w, r)
	default:
		httpapi.WriteJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleAPIGetThemeLogo serves the user-uploaded logo bytes. Responses
// include CSP sandbox + nosniff + immutable cache headers so user-supplied
// SVG can't be coerced into a script-execution context, even on direct
// navigation, and so cache-busting works via the URL alone.
func (h *appearanceAPI) handleAPIGetThemeLogo(w http.ResponseWriter, _ *http.Request) {
	logoBytes, logoExt := h.look.Logo()
	if logoExt == "" || len(logoBytes) == 0 {
		httpapi.WriteJSONError(w, http.StatusNotFound, "no logo set")
		return
	}
	ct := logoContentType(logoExt)
	if ct == "" {
		httpapi.WriteJSONError(w, http.StatusInternalServerError, "logo has unknown extension")
		return
	}
	hdr := w.Header()
	hdr.Set("Content-Type", ct)
	hdr.Set("X-Content-Type-Options", "nosniff")
	hdr.Set("Content-Security-Policy", "sandbox; frame-ancestors 'none'")
	hdr.Set("X-Frame-Options", "DENY")
	hdr.Set("Cache-Control", "public, max-age=86400, immutable")
	_, _ = w.Write(logoBytes)
}

// handleAPIPutThemeLogo accepts a multipart upload, validates it, and persists
// the bytes + extension via the self-synchronized logo store, which publishes
// the new bytes atomically for concurrent readers.
func (h *appearanceAPI) handleAPIPutThemeLogo(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLogoUploadBytes)

	if err := r.ParseMultipartForm(maxLogoUploadBytes); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeLogoTooLarge(w)
			return
		}
		httpapi.WriteJSONError(w, http.StatusBadRequest, "invalid multipart body: "+err.Error())
		return
	}

	file, _, err := r.FormFile("logo")
	if err != nil {
		httpapi.WriteJSONError(w, http.StatusBadRequest, `missing form field "logo"`)
		return
	}
	defer func() { _ = file.Close() }()

	bytes, err := io.ReadAll(file)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeLogoTooLarge(w)
			return
		}
		httpapi.WriteJSONError(w, http.StatusBadRequest, "failed to read logo: "+err.Error())
		return
	}
	if len(bytes) > httpapi.MaxUserLogoBytes {
		writeLogoTooLarge(w)
		return
	}
	if len(bytes) == 0 {
		httpapi.WriteJSONError(w, http.StatusBadRequest, "empty logo")
		return
	}

	mime := sniffLogoMime(bytes)
	ext := logoExtForMime(mime)
	if ext == "" {
		httpapi.WriteJSONError(w, http.StatusBadRequest,
			fmt.Sprintf("unsupported format: %s (accepted: image/png, image/jpeg, image/svg+xml, image/webp)", mime))
		return
	}

	url, err := h.edit.SaveLogo(r.Context(), bytes, ext)
	if err != nil {
		h.writeSaveError(w, r, "Changing the logo", "failed to save logo", err)
		return
	}

	httpapi.WriteJSON(w, map[string]any{
		"ok":      true,
		"logoUrl": url,
	})
}

// handleAPIDeleteThemeLogo clears the persisted logo. Idempotent: if no
// logo is set the call still succeeds (the on-disk Delete is itself
// idempotent), so callers that don't track current logo state can just
// hit the endpoint.
func (h *appearanceAPI) handleAPIDeleteThemeLogo(w http.ResponseWriter, r *http.Request) {
	if err := h.edit.DeleteLogo(r.Context()); err != nil {
		h.writeSaveError(w, r, "Removing the logo", "failed to delete logo", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sniffLogoMime detects the content type from the leading bytes.
// http.DetectContentType returns SVG payloads as "text/xml" or
// "text/plain" depending on the prologue; normalize those to image/svg+xml
// when the body looks like SVG so users don't have to worry about a BOM
// or a missing XML declaration.
func sniffLogoMime(b []byte) string {
	mime := http.DetectContentType(b)
	if i := strings.IndexByte(mime, ';'); i >= 0 {
		mime = strings.TrimSpace(mime[:i])
	}
	if mime == "image/svg+xml" {
		return mime
	}
	if (mime == "text/xml" || mime == "text/plain" || mime == "application/xml") && looksLikeSVG(b) {
		return "image/svg+xml"
	}
	return mime
}

// looksLikeSVG checks whether the byte stream is an SVG document — i.e.
// whether the first real element is <svg, after optional whitespace, a
// UTF-8 BOM, an XML prologue, a doctype declaration, or comments.
//
// A loose slices.Contains("<svg") would let polyglots through ("<?xml ?><!--
// junk --><div><svg>...</svg><script>...</script>"). We rely on the
// browser <img> sandbox + CSP for ultimate safety, but a tight server
// sniff keeps the trust boundary simple to reason about.
func looksLikeSVG(b []byte) bool {
	const window = 1024
	if len(b) > window {
		b = b[:window]
	}
	s := string(b)
	s = strings.TrimPrefix(s, "\uFEFF")
	for {
		s = strings.TrimLeft(s, " \t\r\n")
		if s == "" {
			return false
		}
		if s[0] != '<' {
			return false
		}
		lower := strings.ToLower(s)
		switch {
		case strings.HasPrefix(lower, "<svg"):
			rest := s[4:]
			if rest == "" {
				return true
			}
			r := rest[0]
			return r == ' ' || r == '\t' || r == '\r' || r == '\n' || r == '/' || r == '>'
		case strings.HasPrefix(lower, "<?xml"),
			strings.HasPrefix(lower, "<!doctype"),
			strings.HasPrefix(lower, "<!--"):
			term := ">"
			if strings.HasPrefix(lower, "<!--") {
				term = "-->"
			}
			i := strings.Index(s, term)
			if i < 0 {
				return false
			}
			s = s[i+len(term):]
			continue
		default:
			return false
		}
	}
}

// writeLogoTooLarge sends a structured 413 carrying the server-side
// limit so the SPA can render an accurate error message without
// duplicating the constant.
func writeLogoTooLarge(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusRequestEntityTooLarge)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error":    fmt.Sprintf("logo too large: max %d bytes", httpapi.MaxUserLogoBytes),
		"maxBytes": httpapi.MaxUserLogoBytes,
	})
}

// logoContentType returns the response Content-Type for a stored logo.
// Returns "" for unknown extensions so callers can decide whether to
// serve the bytes (we choose not to — see handleAPIGetThemeLogo).
func logoContentType(ext string) string {
	switch ext {
	case "png":
		return "image/png"
	case "jpeg":
		return "image/jpeg"
	case "svg":
		return "image/svg+xml"
	case "webp":
		return "image/webp"
	}
	return ""
}

// logoExtForMime maps a sniffed mime type to the canonical extension we
// persist. Returns "" for any mime not in the allowlist.
func logoExtForMime(mime string) string {
	switch mime {
	case "image/png":
		return "png"
	case "image/jpeg":
		return "jpeg"
	case "image/svg+xml":
		return "svg"
	case "image/webp":
		return "webp"
	}
	return ""
}
