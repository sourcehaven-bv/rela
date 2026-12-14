---
id: RR-6IFZBA3
type: review-response
title: related() refuses callers who read the source only on named faces
finding: The traversal cannot be gated for such a role, so every copy by it is refused.
severity: minor
resolution: It fails closed. The guide names the limit and points to relations:, which was checked to work for such a role.
status: addressed
---
