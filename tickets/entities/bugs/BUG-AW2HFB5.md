---
id: BUG-AW2HFB5
type: bug
title: Relation write union ignores relation_grants holders
description: 'A role that may write a relation type only through a relation_grants: permission lifts nothing in the relation write union (BUG-826XOX), so a role with a restricting relations: block still narrows it.'
priority: low
status: backlog
---
