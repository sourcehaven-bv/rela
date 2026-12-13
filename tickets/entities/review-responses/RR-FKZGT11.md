---
id: RR-FKZGT11
type: review-response
title: Constructor nil check, identity errors, severity, pointer
finding: New should reject a nil checker when guards name rules; identity errors should not become findings; severity semantics unstated; pointer meaning.
severity: nit
resolution: NewCopyAffordances rejects a nil checker, and Manager.CopyState refuses a copy that names rules when no checker is wired (fail closed, tested). entitymanager.New does not take the checker because Deps is at its field cap. Identity errors propagate; any severity refuses (documented); pointer left empty.
status: addressed
---
