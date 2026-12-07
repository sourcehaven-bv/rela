---
id: RR-C2SMA6F
type: review-response
title: Collector loses locks while S3 still deletes
finding: A session ended by idle_in_transaction_session_timeout or statement_timeout during DeleteObjects releases the object locks while the request still runs, so a writer can commit a row naming an object that is then deleted.
severity: significant
resolution: The collector transaction sets idle_in_transaction_session_timeout and statement_timeout to 0 with SET LOCAL. The residual case (a session killed by hand or a dropped connection during the request) is documented in the protocol comment in blob.go.
status: addressed
---
