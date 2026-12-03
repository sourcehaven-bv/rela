---
id: RR-JHMNC8Q
type: review-response
title: Untrusted ref string
finding: The ref comes from the CLI. It must not reach a shell.
severity: minor
resolution: Ref is passed as one argv element to git rev-parse --verify (no shell); refs starting with - are refused so they cannot act as options. Env from cmdexec.Environ. Output names only schema elements, which are not secret.
status: addressed
---
