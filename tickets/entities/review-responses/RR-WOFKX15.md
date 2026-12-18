---
id: RR-WOFKX15
type: review-response
title: State-rows test now reads a second boot
finding: Seeding needs a first build, so the warning is read from the second boot over the same store.
severity: minor
resolution: The test doc now says the store already holds the rows. The warning comes from two CountEntities calls, so the boot count does not matter.
status: addressed
---
