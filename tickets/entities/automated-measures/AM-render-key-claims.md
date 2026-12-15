---
id: AM-render-key-claims
type: automated-measure
title: 'Test: callers with other claims never share a document render'
description: Asserts that the key of a shared render differs for each claim that can change rights, and that its parts cannot run together.
kind: test
location: internal/httpapi/writemode_document_test.go (TestRenderKey)
status: active
---
