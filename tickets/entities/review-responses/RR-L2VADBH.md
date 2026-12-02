---
id: RR-L2VADBH
type: review-response
title: 'Code: SPA check runs before the tenant subcommand'
finding: 'A build without the SPA refused rela-server tenant commands, which never serve the UI.'
severity: minor
resolution: 'cmd/rela-server skips the SPA check for the tenant admin command.'
status: addressed
---
