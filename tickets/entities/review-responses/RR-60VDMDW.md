---
id: RR-60VDMDW
type: review-response
title: Leak check relies on a temp-dir substring
finding: On macOS the resolved root only matched by coincidence.
severity: nit
resolution: Also check filepath.EvalSymlinks(root).
status: addressed
---
