---
id: RR-4SUJFYX
type: review-response
title: Row order mismatch could pass unnoticed
finding: Ids, titles and insertion order all sorted the same, so a backend ordering windowed and full reads by different keys would still pass.
severity: significant
resolution: Faced rows are created in a scrambled order with titles that sort against the id; extra unfaced rows are inserted out of id order.
status: addressed
---
