---
id: BUG-821TEB
type: bug
title: Failed assembly leaks mail, GC and soft-delete goroutines
description: startBackgroundServices starts mail, GC sweep and soft-delete before finishAssembly, which can still fail; on that path only the job queue is closed. MCP reload leaks them once per bad save.
priority: medium
why1: Workers could survive a failed startup without a returned Services to close.
why2: Mail and migration and soft-delete GC start before finishAssembly.
why3: Final assembly can still reject a flow that names an invalid form.
why4: Cleanup was historically owned only by the successfully assembled Services.
why5: Success and failure had separate lists of worker callbacks and no regression covering all three on failure.
prevention: Share workerStops and inject a late flow error with memory mail enabled in a goleak test.
started: "2026-12-29"
completed: "2026-12-29"
status: done
---
