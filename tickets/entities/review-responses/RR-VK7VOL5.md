---
id: RR-VK7VOL5
type: review-response
title: Content-free list row can reach the edit form; body save unguarded
finding: The entities store caches list rows for fetchEntity; DynamicForm can open a row without its body, and a body save then PATCHes content with no precondition.
severity: significant
reason: 'Predates this ticket: before TKT-JOD7Y24 the cached list row had no tokens at all, so the body save was equally unguarded. Fixing it means changing how the entities store caches list rows, which is separate work. Tracked as BUG-70P4Y27.'
status: deferred
---
