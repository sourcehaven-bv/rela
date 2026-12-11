---
id: RR-FPCNM0J
type: review-response
title: RegionNames is a mutable exported slice
finding: Any importer could change rela-docs' closed vocabulary.
severity: minor
resolution: doccapture.RegionNames is now a func returning a copy of a fixed array.
status: addressed
---
