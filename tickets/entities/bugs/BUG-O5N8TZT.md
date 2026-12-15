---
id: BUG-O5N8TZT
type: bug
title: Concurrent document renders ignore the role claims
description: Two requests of one user with other role claims can share one document render.
priority: high
effort: xs
why1: The key of a shared render left out the role claims of the token.
why2: The key lists the parts of a caller one by one. Roles were added to the principal later and nobody extended the key.
why3: No test compared the keys of callers that differ only in one claim.
why4: The key was first made for saving work, when every render of a document gave the same result. Rights came in later.
why5: Nothing tells who adds a claim to the principal that keys elsewhere list its parts.
prevention: TestRenderKey has a case for each claim that can change rights, and the key quotes its parts.
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Description

Two requests that render the same document at the same moment can share one
render. The key that decides this left out the role claims of the token. A
policy can grant rights on those claims (`asserted_role_assignments`). So two
requests of one user, with the same client type, scopes and write mode but other
roles, could get a document that was rendered with the rights of the other
request.

Found in the security review of sourcehaven-bv/rela#417
(sourcehaven-bv/rela#450). It existed before that change.

## Reproduction

`TestRenderKey` builds the key for a caller with and without a role. The keys
were equal. They were also equal when a separator inside one part made up for
another part.

## Fix

The key now holds the roles and the organisation, and quotes its parts.
