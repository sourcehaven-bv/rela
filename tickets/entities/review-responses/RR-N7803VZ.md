---
id: RR-N7803VZ
type: review-response
title: Overlapping deletes fail
finding: A shared edge, a child with its owner, and types with faces each gave a false conflict.
severity: significant
resolution: 'Design: all digests are compared before the first delete, the delete of a child merges into that of its owner, and the family version is compared as a whole.'
status: addressed
---
