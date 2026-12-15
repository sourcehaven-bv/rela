---
id: RR-Q4R0UAG
type: review-response
title: Soft delete does not judge a conditional grant again in its transaction
finding: softDeleteInTx reuses the verdicts from before the transaction, so a row made private in between is still deleted.
severity: significant
resolution: It drops row-dependent verdicts first, like hard delete. Case added to TestRowGrants_RecheckedInTx.
status: addressed
---
