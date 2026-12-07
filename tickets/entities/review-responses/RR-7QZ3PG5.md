---
id: RR-7QZ3PG5
type: review-response
title: Markdown and HTML cache writes not atomic
finding: Two separate state.Put calls could pair mismatched halves under concurrent renders.
severity: minor
resolution: The Markdown file carries the HTML's SHA-256 and is dropped on mismatch; TestDocuments_CachedMarkdownPairsWithItsHTML.
status: addressed
---
