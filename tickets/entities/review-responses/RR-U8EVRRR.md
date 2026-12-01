---
id: RR-U8EVRRR
type: review-response
title: Fail closed when htmlmd errors
finding: The plan must say what happens when htmlmd rejects a value (over MaxInput) or finds no fixed point. Inserting it raw would reopen the hole.
severity: significant
resolution: On any htmlmd error the value is escaped with EscapeMarkdown, so it renders as literal text.
status: addressed
---
