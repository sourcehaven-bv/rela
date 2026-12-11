---
id: RR-W7GLZ4A
type: review-response
title: rowToDatabase should match hash and gen
finding: rowToDatabase reads hash and gen and should match both when it writes.
severity: nit
resolution: The UPDATE matches object_sha256 and object_gen.
status: addressed
---
