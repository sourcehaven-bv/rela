---
id: TKT-OQQ48UH
type: ticket
title: 'Notifications for watchers and assignees: relation recipients, comment trigger, relation-end notify, relation toggle'
kind: enhancement
priority: medium
effort: xl
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

## Description

People are attached to an entity through relations: assignees by one relation,
watchers by another (entity to person). A declared notifications pile should
tell these people when something relevant happens to the entity, with read
state, actor and reason, and never tell a person about their own action. Today
four gaps force operators to fill the pile from Lua, which loses read state,
actor and reason.

1. **Recipients reached by a relation.** `notify` reads recipients only from
a property, on the entity or at the end of a `via` path. A path that ends on a
person cannot use that person as the recipient. Request: `notify` can send to
the persons a relation path reaches, and to the union of several paths
("everyone linked as assignee or watcher").
2. **Notify on a new comment.** Adding a comment fires no trigger. Request: a
new comment on an entity can notify the people involved in it, except the
author. The pile item shows who commented.
3. **Notify the person a relation links.** `relation_created` fires for the
relation's source. When the assignment relation runs from the person to the
task, the rule fires on the person and cannot name the task. Request: on a
relation write, notify the person at one end about the entity at the other end
("Alice assigned you to TASK-12").
4. **A relation toggle button.** Pile toggles are private, so a trigger
cannot see who watches an entity. Request: a toggle button on the entity page
that creates or removes a configured relation between the current user and the
entity ("Follow" / "Unfollow"). It is pressed while the relation exists. The
normal ACL for writing that relation applies.

## Expected result

Assignees and watchers get notifications for creation, status changes,
assignment and comments, with read state, actor and reason. Nobody is notified
of their own action. All of it is configuration, with no Lua.
