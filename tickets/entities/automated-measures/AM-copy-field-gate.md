---
id: AM-copy-field-gate
type: automated-measure
title: Unguarded copy refuses a mapping onto a field the caller may not write
description: An entitymanager test runs an unguarded copy whose mapping targets a read-only field for the caller and asserts the copy is refused.
kind: test
location: internal/entitymanager/copy_fieldgate_test.go TestCopy_UnguardedCopyPassesTheFieldGate; internal/httpapi/copy_edges_test.go TestCopy_MappedFieldsPassTheFieldGate
status: active
---
