---
id: AM-document-render-key
type: automated-measure
title: Callers with different rights never share a document render
description: Tests that the key of a shared render holds the client type, scopes and write mode.
kind: test
location: internal/httpapi/writemode_document_test.go
status: active
---

The tests compare the key for callers that differ in one point, and run two
renders of one document at the same moment.
