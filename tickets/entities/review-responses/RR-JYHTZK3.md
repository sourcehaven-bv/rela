---
id: RR-JYHTZK3
type: review-response
title: Interaction with create_if_missing.template unchecked
finding: Markdown headings in content could collide with sections of a create template if the two are merged.
severity: minor
reason: 'Not an issue: templating.ApplyEntity uses the template body only when content is empty, so content replaces it.'
status: wont-fix
---
