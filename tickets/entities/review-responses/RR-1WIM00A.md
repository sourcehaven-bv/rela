---
id: RR-1WIM00A
type: review-response
title: 'Design: global validator hook fails open'
finding: A binary without the UI package would skip quick_entry/about validation; about links reach href unchecked.
severity: significant
resolution: ValidateConfig fails closed when a UI key is set and no UI validator is registered, and uiconfig drops invalid about links when serving.
status: addressed
---
