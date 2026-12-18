---
id: BUG-BMOPSR5
type: bug
title: A document render is shared between clients of one user with different ceilings
description: Two clients of one user that open the same document at the same moment share one render, also when a client ceiling gives them different rights.
priority: high
effort: s
why1: The key of the shared render held only the document, user and tool.
why2: The key was written when the user and the tool decided everything a caller may read.
why3: Client baselines and scope grants later made the rights depend on the token too, and no test tied the key to what decides the rights.
why4: The client ceiling is applied where data is read. A key that combines requests is not a read, so the review of the ceiling did not look at it.
why5: The key lists its parts by hand. Nothing links it to the facts that decide a caller's rights.
prevention: TestRenderKey fails when two callers that differ in client type, scopes or write mode share a key.
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Description

Two requests for the same document that run at the same moment share one render.
The key of that shared render held the document, the user and the tool. It did
not hold the client type or the scopes of the token.

A client with a ceiling from `client_baselines` or `scope_grants` could
therefore receive the render of the same user's less restricted client. The
output could show rows or fields that the client's ceiling hides.

## Reproduction

1. Give the type `agent` a baseline that hides a type or field.
2. Let one user open a document in the browser, and let an agent with that user's token request the same document while the first render runs.
3. The agent receives the render made with the user's full rights.

## Expected Behavior

Only requests with the same rights share a render.

## Impact

Only deployments with client baselines or scope grants, only between two clients
of one user, and only while a render runs. A request never received another
user's render. A script render is not kept after it is sent.
