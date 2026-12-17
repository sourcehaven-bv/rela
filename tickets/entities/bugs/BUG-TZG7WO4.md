---
id: BUG-TZG7WO4
type: bug
title: Configure waits for its own embedded UI submission to drain
description: Submitting Configure through the host loopback times out because the server waits for the enclosing UI write to finish.
why1: Save waits for a write that cannot finish
why2: The outer UI submit remains in flight while Configure runs
why3: Only direct Configure URLs are classified as configuration writes
why4: The record drain classifies requests before UI routing
why5: Coverage assumed all saves enter through the external API
prevention: Exercise the nested Configure call and retain the independent record writer check
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

With configuration editing enabled, submit a list title change through Sail.
Preview succeeds but save returns busy after the write drain timeout. Direct
Configure requests succeed. A nested save must let other writes drain without
waiting on the enclosing submit.
