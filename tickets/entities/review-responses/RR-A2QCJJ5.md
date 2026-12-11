---
id: RR-A2QCJJ5
type: review-response
title: Safety rationales lost in the comment purge
finding: The At-not-Discover rule (TKT-SK2QQW) and the svc.Close-before-scratchCleanup order in docssite/server.go were only in removed body comments; the api client closed-check and needUI rationale and the scratchBackend nil contract too.
severity: significant
resolution: Moved each into the function docs of standUp, project.close, APIClient.Do and scratchBackend.
status: addressed
---
