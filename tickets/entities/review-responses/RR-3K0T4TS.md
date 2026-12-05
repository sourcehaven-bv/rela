---
id: RR-3K0T4TS
type: review-response
title: readQuery doc and Any reliance undocumented
finding: The readQuery doc still said AllowAll whenever a global role reads the type. The new path has no top-level HasInbound fallback for a backend that ignores Any.
severity: minor
resolution: Rewrote the readQuery doc. globalFacesRead's doc states it relies on every backend honoring Any which the store conformance pins.
status: addressed
---
