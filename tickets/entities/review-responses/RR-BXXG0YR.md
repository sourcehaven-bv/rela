---
id: RR-BXXG0YR
type: review-response
title: Row tokens issued for redacted properties
finding: fieldVersionsOf skipped only properties named in _redacted, which list rows never set, so a viewer got tokens for hidden properties and could test guessed values.
severity: critical
resolution: 'Fixed on develop by 015bad220 (#214): row tokens use visibility-only verdicts, so a redacted property gets none; viewer goldens updated.'
status: addressed
---
