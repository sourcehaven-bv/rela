---
id: RR-5PUX683
type: review-response
title: HTTP analyze drops a violation with an unparseable face
finding: violationIssues skips a finding whose face fails ParseFace without logging.
severity: minor
reason: Fail closed on a gated surface (the security review agrees); the validator only emits faces from stored rows.
status: wont-fix
---
