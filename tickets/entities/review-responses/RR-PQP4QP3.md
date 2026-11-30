---
id: RR-PQP4QP3
type: review-response
title: Header drift drops edit links silently
finding: If the Lua header wording changes then generated pages lose their link with no message.
severity: nit
resolution: The hook logs an info line for a generated page whose header names no source.
status: addressed
---

If the Lua header wording changes then generated pages lose their link with no
message.
