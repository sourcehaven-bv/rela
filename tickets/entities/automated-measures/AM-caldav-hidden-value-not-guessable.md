---
id: AM-caldav-hidden-value-not-guessable
type: automated-measure
title: 'Regression test: a CalDAV write answers the same whatever a hidden value is'
description: Sends one PUT against rows that differ only in a property hidden by visible:. The status, ETag, body and the writes to visible properties must be the same for each row.
kind: test
location: internal/httpapi/caldav_hidden_field_test.go:TestCalDAV_HiddenValueIsNotGuessable
status: active
---
