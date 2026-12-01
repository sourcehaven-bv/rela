---
id: RR-V8TQWEC
type: review-response
title: Sanitiser cost is quadratic in block size
finding: 'CISO review on #108: a run of [ makes SanitizeMarkdown quadratic (3.2 s at 64 KB); a timeout does not stop it, so a few requests can exhaust webhook capacity.'
severity: significant
resolution: Body split into blocks at blank lines; blocks over 4 KiB and bodies over 32 KiB are escaped. Worst case about 0.2 s; pinned by TestSanitizeMarkdown_HostileInputIsBounded. Threat model updated.
status: addressed
---
