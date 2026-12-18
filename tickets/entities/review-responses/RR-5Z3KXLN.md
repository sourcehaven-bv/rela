---
id: RR-5Z3KXLN
type: review-response
title: Allowlist covers only schema, app and flows
finding: acl.yaml, schedules.yaml and mail-templates.yaml have no allowlist, so the claim that mail templates are declarative cannot hold.
severity: significant
resolution: 'Addressed in the design: these files are wholly capability until each gets an allowlist covered by TestAllowlist_ClassifiesEveryKey.'
status: addressed
---
