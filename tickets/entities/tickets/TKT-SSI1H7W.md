---
id: TKT-SSI1H7W
type: ticket
title: Keep the git token out of dataentryconfig.Config
kind: chore
priority: medium
status: backlog
---

## Description

dataentryconfig.Config.Git (git.Config) has an exported Token field (yaml "-").
uiconf.Config aliases dataentryconfig.Config, so a UI module receives the token.
Move the token to rela-side wiring so the UI config carries no secret. Found in
the TKT-87UTIW8 design review.
