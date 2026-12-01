package uihost

import (
	"path"
	"strings"
)

// MaxUserLogoBytes caps an uploaded logo.
const MaxUserLogoBytes = 256 << 10

// LogoContentType returns the Content-Type for a stored logo extension, or
// "" for an extension outside the allowlist.
func LogoContentType(logoExt string) string {
	switch logoExt {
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

// LogoExtForMime maps a sniffed mime type to the extension a logo is stored
// with, or "" for a type outside the allowlist.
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

var entryContentTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".htm":   "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".gif":   "image/gif",
	".webp":  "image/webp",
	".ico":   "image/x-icon",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".wasm":  "application/wasm",
	".txt":   "text/plain; charset=utf-8",
	".map":   "application/json",
}

// AppEntryContentType returns the Content-Type of an app or custom/ file by
// extension, from a fixed allowlist. Any other extension gets
// application/octet-stream, which a browser under nosniff neither runs nor
// renders.
func AppEntryContentType(entry string) string {
	if ct, ok := entryContentTypes[strings.ToLower(path.Ext(entry))]; ok {
		return ct
	}
	return "application/octet-stream"
}
