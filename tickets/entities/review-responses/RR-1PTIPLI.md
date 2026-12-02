---
id: RR-1PTIPLI
type: review-response
title: Markdown ref in append_section can forge a heading
finding: 'A markdown: value flattened into an append_section block keeps a leading ## as a heading.'
severity: minor
reason: 'The parent branch already refuses a markdown: reference in append_section content at load time.'
status: wont-fix
---
