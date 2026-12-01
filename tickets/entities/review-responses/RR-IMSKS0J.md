---
id: RR-IMSKS0J
type: review-response
title: 'Design: UI routes may skip the identity gate'
finding: WithUI routes could mount outside the JWT gate and ACL request.
severity: significant
resolution: Decision requires UI routes inside rela's router chain; PR 2 adds a no-identity test.
status: addressed
---
