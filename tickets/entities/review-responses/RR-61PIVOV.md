---
id: RR-61PIVOV
type: review-response
title: A drafted migration renumbers records when a property is replaced
finding: The draft puts assign_sequence before rename_property. When a hand-kept number becomes a sequence under a new name, every record gets a new number and the old one is orphaned.
severity: significant
resolution: The draft puts renames first, then the numbering, then the computed properties. Pinned by TestGenerate_KeepsReplacedNumbers.
status: addressed
---
