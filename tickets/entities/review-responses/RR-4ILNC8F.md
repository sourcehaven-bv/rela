---
id: RR-4ILNC8F
type: review-response
title: "Mermaid path rewrite is brittle"
finding: "The script derives the mermaid URL by regex on currentScript.src."
severity: nit
reason: "It is tied to a file name in the same directory and covered by the strict build plus a manual render check."
status: wont-fix
---
