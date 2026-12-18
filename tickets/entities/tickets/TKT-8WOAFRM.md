---
id: TKT-8WOAFRM
type: ticket
title: Upgrade every Storybook package to 11 together
kind: chore
status: backlog
---

## Description

#532 raised `@storybook/addon-vitest` to 11.0.0 while `storybook` stayed at 10.6.10. The addon refuses to load with another major version, so the `rela-components` tests failed on develop. #535 reverts it.

Upgrade `storybook` and every `@storybook/*` package to 11 in one change, and
group them in the Dependabot configuration so they are always bumped together.
