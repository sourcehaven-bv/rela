---
id: RR-CC99KEJ
type: review-response
title: Hook output is not field-gated
finding: '[security] The hook''s patch is never checked by the caller''s field gate, so a hook can write a field the caller may not write.'
severity: significant
reason: 'By design (RES-CMIRNKV): the hook is operator code and its change is a system write, like a trigger set. The loader warns for every role whose fields: block omits a property the hook assigns, and GUIDE-flows documents it.'
status: wont-fix
---
