---
id: RR-3POOR5U
type: review-response
title: rela-docs page sources duplicated from the justfile
finding: RELA_DOCS_SOURCES copies the --out lines of docs-example and docs-tutorials; a new rela-docs page would link to the generated file.
severity: minor
reason: Three stable pages; a rela-docs source header is a separate change to rela-docs.
status: deferred
---

RELA_DOCS_SOURCES copies the --out lines of docs-example and docs-tutorials; a
new rela-docs page would link to the generated file.
