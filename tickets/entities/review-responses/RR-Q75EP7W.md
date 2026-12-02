---
id: RR-Q75EP7W
type: review-response
title: 'Code: Main always writes to os.Stderr'
finding: 'Usage and option errors cannot be redirected.'
severity: nit
reason: 'Main is the rela-server program; its stderr is the contract. A WithStderr option can be added later without a break.'
status: wont-fix
---
