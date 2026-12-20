---
id: RR-Z8BGSEI
type: review-response
title: subject literal defined in two packages
finding: flowcfg relateFromSubject and triggers FromSubject both hold the string subject.
severity: nit
reason: They are separate config surfaces with their own docs; a shared const would couple flowcfg to triggers for one string.
status: wont-fix
---
