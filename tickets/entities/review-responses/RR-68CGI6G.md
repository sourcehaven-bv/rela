---
id: RR-68CGI6G
type: review-response
title: Fake never sees SafeFS temp-file rename
finding: SafeFS writes directly on non-OsFS file systems, so the store tests never use the fake's rename-onto-another-entry rule.
severity: minor
reason: The rule is pinned by the fake's own unit test, and the real-directory subtests exercise SafeFS's temp-file rename on macOS. Adding a temp-file path to SafeFS for fakes would change production code for a test.
status: wont-fix
---
