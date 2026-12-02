---
id: RR-NW0AFPP
type: review-response
title: Structural list and table edits read as unchanged
finding: List type, indent, loose/tight and table alignment were not in the unit key, so hasChanges returned false.
severity: significant
resolution: Key holds ordered, depth, loose and alignment; a pair whose keys differ is a change. Renumbering alone stays equal on purpose.
status: addressed
---
