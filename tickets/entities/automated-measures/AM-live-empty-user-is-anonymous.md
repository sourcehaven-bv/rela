---
id: AM-live-empty-user-is-anonymous
type: automated-measure
title: An empty user counts as the anonymous live identity
description: A live test stamps an empty user and checks it skips the per-identity cap and never joins presence, on _events and Host.Watch.
kind: test
location: internal/httpapi/live_watch_test.go
status: proposed
---
