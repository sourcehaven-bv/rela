---
id: RR-9QDTNWM
type: review-response
title: npm view stderr breaks the already-published check
finding: stderr was merged into the output, so an npm warning made an existing version look unpublished and the rerun failed with E403.
severity: minor
resolution: stderr goes to a file; E404 is searched in both streams with grep - file.
status: addressed
---
