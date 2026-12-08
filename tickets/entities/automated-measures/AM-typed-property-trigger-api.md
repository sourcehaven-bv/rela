---
id: AM-typed-property-trigger-api
type: automated-measure
title: 'API test: property trigger fires on a JSON number'
description: Drives an on.property trigger on an integer property through the PATCH handler with a JSON number, and checks that writing the same number back as 5.0 fires nothing.
kind: test
location: internal/httpapi/typed_property_trigger_test.go (TestPatch_IntegerPropertyFiresTrigger)
status: active
---
