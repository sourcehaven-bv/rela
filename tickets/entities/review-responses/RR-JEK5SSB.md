---
id: RR-JEK5SSB
type: review-response
title: Leftover secrets.yaml not checked once a credential exists
finding: '[security] Only the active source was checked, so a secrets.yaml left after a move to a credential stayed readable.'
severity: significant
resolution: secrets.ProjectFiles returns both files; the error says to delete the file; a test covers it.
status: addressed
---
