---
id: AM-golden-piles-build-independent
type: automated-measure
title: Golden pile routes are served the same on every build tag
description: The golden fixture injects its seeded piles store through appbuildtest.WithPileStore, so TestGoldenParity pile cases match under -tags postgres and the default build; TestNew_WithPileStore pins the option.
kind: test
location: internal/dataentry/golden_fixture_test.go; internal/appbuild/appbuildtest/fixture_test.go
status: active
---
