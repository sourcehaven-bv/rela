---
id: RR-GP362V8
type: review-response
title: 'Code: multi-type lists skip the group colour check'
finding: validateListsGroupBy skipped a list without a single entity type before checking colours; ResolveListGroupClasses assumes every colour was validated.
severity: significant
resolution: validateListGroupColors now runs before the entity-type skip; TestValidateListGroupColors_MultiTypeList pins it.
status: addressed
---
