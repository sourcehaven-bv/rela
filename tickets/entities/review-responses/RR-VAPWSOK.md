---
id: RR-VAPWSOK
type: review-response
title: BodyWatch does not check GroupPager forwarding
finding: A decorator dropping GroupPager would silently switch to the fallback in tests.
severity: minor
reason: Test-only; the sqlite budget test now fails if the native path is lost behind Counting.
status: deferred
---
