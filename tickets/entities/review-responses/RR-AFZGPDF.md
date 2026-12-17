---
id: RR-AFZGPDF
type: review-response
title: Relation content is lost between plan and store
finding: MCP and Lua pass relation content, but the stored op rejects a body for a relation.
severity: significant
resolution: A relate op may carry a body. All other fields that cannot be carried are refused.
status: addressed
---
