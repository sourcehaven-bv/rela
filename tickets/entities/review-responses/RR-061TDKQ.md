---
id: RR-061TDKQ
type: review-response
title: Configure audit omits applied migrations
finding: '[security] A Configure save writes every pending data-entry migration but the audit named only the editor''s paths.'
severity: minor
resolution: 'The injected MigrateDataEntry returns the applied names; the audit summary adds ''data-entry.yaml migrated: <names>'' when bytes differ. Tested both ways.'
status: addressed
---
