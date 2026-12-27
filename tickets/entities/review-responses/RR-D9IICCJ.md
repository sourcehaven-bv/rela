---
id: RR-D9IICCJ
type: review-response
title: 'Design: Clone, restore and whole-entity saves would be refused'
finding: The clone handler copies all properties, restore onto a live row unsets a missing number, and a save by a reader who cannot see the number omits it. The read-only check would refuse all three.
severity: significant
resolution: The plan pins an omitted number in whole-entity updates, drops it in the clone handler and leaves it out of a restore. Each has a test.
status: addressed
---
