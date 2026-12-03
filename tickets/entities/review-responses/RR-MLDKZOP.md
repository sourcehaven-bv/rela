---
id: RR-MLDKZOP
type: review-response
title: 'Security: TenantShell got an unscoped config loader'
finding: 'Passing the shared config Load func to the UI gave it a reader for any project config file.'
severity: significant
resolution: 'rela loads only data-entry.yaml and passes the bytes; WithTenantShell takes func([]byte) http.Handler.'
status: addressed
---
