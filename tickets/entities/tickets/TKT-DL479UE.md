---
id: TKT-DL479UE
type: ticket
title: 'uihost: in-process API and live-watch seams for UIs'
kind: enhancement
priority: high
effort: m
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

## Description

A UI built on `uihost` reads the project only through rela's REST API. Today it
cannot: `uihost.Host` carries no reader, and an out-of-process adapter hits
Origin, JWT-header and headless-config problems. The Halyard UI (FEAT-ZLINUXW)
needs two seams on `uihost.Host`:

- `API http.RoundTripper`: serves `/api/v1` plus rela's UI routes in process, for the identity bound when the request passed rela's `/api/` edge. It refuses a context that did not pass that edge (a `Mount` handler, open-ACL mode included) with 401 and runs no handler. It reuses the ACL request bound at the edge; a Watch round's context carries none, so the loopback opens one from the stashed principal, as a live replay does. It never mounts a UI's own routes.
- `Watch(ctx, subs, round)`: a live stream on the existing live hub for the principal the transport stamped on ctx, with subscriptions checked like `PUT /api/v1/_events/{conn}/subscriptions`. Each round gets a freshly bound identity; the stream ends at credential expiry or config change.

This amends DEC-QN21QLD ("Host carries no reader"): Host may carry capabilities
that refuse unless the request passed the `/api/` edge.

Threat model and security requirements: PLAN-ZYIIUKE (Security Considerations)
and the DEC-QN21QLD amendment, reviewed by go-architect before implementation.
