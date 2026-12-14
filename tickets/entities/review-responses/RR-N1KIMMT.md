---
id: RR-N1KIMMT
type: review-response
title: Text output drops prose findings after a failed section
finding: Run returned before writeProseText when a section failed, while JSON lists the findings.
severity: significant
resolution: The prose section is always written; the exit code is decided afterwards.
status: addressed
---
