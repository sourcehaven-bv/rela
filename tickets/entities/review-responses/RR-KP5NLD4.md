---
id: RR-KP5NLD4
type: review-response
title: 'Design: Check writes audit records; self-resolve only at HTTP; import and minor rules'
finding: judgeChange audits denials; Resolve checked only in HTTP; manager would import proposals; block rule needs a detector; EditOp vs Resolved; lifetime caps and reload; masked properties permanent.
severity: minor
resolution: Check is a report-only probe; CheckResolution in the manager with rights from the bound request and Resolve in internal/proposer; block rule dropped; ApplyEdit clears Resolved; both lifetimes capped at MaxLifetime and read per operation; masked behaviour documented.
status: addressed
---
