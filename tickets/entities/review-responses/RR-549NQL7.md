---
id: RR-549NQL7
type: review-response
title: Validator signature and message prefix left open
finding: The validator received the whole file, contradicting own-block-only, and message prefixing was undecided.
severity: significant
resolution: 'Decision 3: UIValidator takes the UI''s own section; rela adds the ui.<name>. prefix; Deck''s actions message rephrased.'
status: addressed
---
