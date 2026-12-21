---
id: RR-99RYN5T
type: review-response
title: Attachment scan rejection sends scanner stderr
finding: attachment.RejectionReason includes scanner stderr or cmdexec temp-dir errors with host paths; the MCP and HTTP attachment paths send it.
severity: minor
reason: Pre-existing in the attachment package and shared with the HTTP upload path; the fix belongs in CmdRunner.Scan, outside the MCP classifier.
status: deferred
---
