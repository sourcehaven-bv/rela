---
id: RR-483MDTL
type: review-response
title: Rows left unwritten by a resolution were not re-checked
finding: A keep-live resolution that left nothing to write was not compared inside the transaction.
severity: significant
resolution: Their raw versions are kept and compared in the transaction; a concurrent-change test fails without it.
status: addressed
---
