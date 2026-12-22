---
id: RR-SJ4ENO0
type: review-response
title: Sweep could write the Go cache that the release restores
finding: setup-go saves the build cache under a key that the release job shares, and the sweep runs third-party code.
severity: significant
resolution: 'The sweep job sets cache: false.'
status: addressed
---
