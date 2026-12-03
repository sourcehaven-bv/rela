---
id: RR-1AHNXJN
type: review-response
title: Ref schema names reach the draft unchecked
finding: 'CISO review #2746: the --ref schema loads without name validation, so a property name with a line break becomes an active step in the draft.'
severity: minor
resolution: CheckDraftNames refuses any type, property, relation, face or enum name with a control character before Generate; TestMigrateDiff_RefusesControlCharacterNames.
status: addressed
---
