---
id: RR-B90LJ3H
type: review-response
title: Erasing one content state showed a proposer that a hidden entity was deleted
finding: After a state erase a pending create became own again and kept its id.
severity: significant
resolution: Creates that are no longer own are marked as adding a state before ids are blanked. New case in TestHiddenLooksDeleted.
status: addressed
---
