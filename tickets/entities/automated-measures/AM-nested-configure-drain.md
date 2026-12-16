---
id: AM-nested-configure-drain
type: automated-measure
title: Only the enclosing UI write leaves the Configure drain
description: The nested submission test checks that the server suspends the enclosing write count only during Configure and keeps the UI request in flight until it returns.
kind: test
location: pkg/relaserver/configure_test.go (TestPause_NestedConfigure)
status: active
---
