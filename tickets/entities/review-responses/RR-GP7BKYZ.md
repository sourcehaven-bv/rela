---
id: RR-GP7BKYZ
type: review-response
title: Orphan cleanup untested
finding: The existing test now fails before the entity write.
severity: minor
resolution: The write rule case on both paths refuses after the entity write and asserts that the entity is gone.
status: addressed
---
