package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
)

// User-uploaded theme assets are stored under .rela/theme/. The bytes
// file ("theme/logo") is opaque; the sidecar ("theme/logo.ext") records
// the inferred extension so the GET handler can set Content-Type without
// re-sniffing on every request.
const (
	userLogoFile    = "theme/logo"
	userLogoExtFile = "theme/logo.ext"

	// MaxUserLogoBytes caps user-uploaded logos. Sidebar logos render at
	// ~28px tall; 256 KiB is generous for that display size.
	MaxUserLogoBytes = 256 << 10
)

// allowedLogoExts is the canonical extension set we persist. The PUT
// handler maps sniffed mime types into one of these; no other value is
// ever written.
var allowedLogoExts = map[string]struct{}{
	"png":  {},
	"jpeg": {},
	"svg":  {},
	"webp": {},
}

// hashLogoBytes returns a short content hash used as a cache-busting
// query parameter. 12 hex chars (48 bits) is far more than enough for a
// per-workspace single-logo slot: a collision would mean a stale cached
// image gets served until the cache expires (not a no-op), but the
// probability of that on a single-logo workspace is effectively zero.
func hashLogoBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:6])
}

// LogoContentType returns the response Content-Type for a stored logo.
// Returns "" for unknown extensions so callers can decide whether to
// serve the bytes (we choose not to — see the logo GET handler in internal/dataentry).
func LogoContentType(ext string) string {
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

// LogoExtForMime maps a sniffed mime type to the canonical extension we
// persist. Returns "" for any mime not in the allowlist.
func LogoExtForMime(mime string) string {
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
