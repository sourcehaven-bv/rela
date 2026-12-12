---
id: RR-8NI6EEC
type: review-response
title: Per-run paths must not reach the macOS socket allowlist or the shared runner slice
finding: Merging into ExtraReadOnly widens macOS connects and can race on the shared backing array.
severity: minor
resolution: Separate Spec.ReadOnly field; tests pin cross-run isolation and the darwin profile.
status: addressed
---
