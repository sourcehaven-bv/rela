---
id: RR-V8MDCU5
type: review-response
title: Form renders rows as text and overwrites the list
finding: widget.go falls back to text; a form save would write a string over the list.
severity: significant
resolution: 'Built: rows has no form widget in v1; the SPA shows rows read-only through RowsWidget, and generic forms do not edit them. No config load check was added.'
status: addressed
---
