---
id: RR-BMW2T4C
type: review-response
title: Copy skipped the in-transaction field recheck
finding: PATCH asks FieldGate.WriteRecheck inside its transaction so a flow run that starts after the first check still refuses; the copy did not.
severity: significant
resolution: The copy keeps the recheck on its plan, runs it inside auditTx and records a refusal after the transaction; TestCopy_FieldVerdictIsAskedAgainInTheTransaction.
status: addressed
---
