---
id: RR-AR9A0UQ
type: review-response
title: Docs edit in generated tree
finding: Reviewer believed docs/data-entry/api-reference.md is generated.
severity: significant
reason: docs/data-entry/api-reference.md has no source entity in docs-project/ (grep for its headings finds none), so it is maintained by hand. Editing it directly is the correct place; moving the text to docs-project would create a second copy.
status: wont-fix
---
