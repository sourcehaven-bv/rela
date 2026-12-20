---
id: AM-incoming-relation-meta-judged-on-source
type: automated-measure
title: 'Test: incoming relation writes redact meta on the edge source'
description: A policy whose relation-meta grants differ between the source and target rows; an incoming relation PATCH and DELETE serve and hash only the meta the source row's grants show.
kind: test
location: internal/httpapi/relation_create_response_test.go TestV1IncomingRelationWrite_JudgesMetaOnSource
status: active
---
