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
)

// hashLogoBytes returns a short content hash used as a cache-busting
// query parameter. 12 hex chars (48 bits) is far more than enough for a
// per-workspace single-logo slot: a collision would mean a stale cached
// image gets served until the cache expires (not a no-op), but the
// probability of that on a single-logo workspace is effectively zero.
func hashLogoBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:6])
}
