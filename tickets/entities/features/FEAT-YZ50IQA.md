---
id: FEAT-YZ50IQA
type: feature
title: 'Sequence properties: readable, automatically assigned numbers'
summary: A schema-declared property that receives the next number of a series on create, with a format and a period after which the count restarts.
description: A type can declare a property that holds a readable number, such as INV/2026/0042. rela assigns the number when the entity is created. The schema declares the format and when the count restarts. Nobody can edit the number. The entity id stays separate, so relations do not depend on the number.
priority: medium
status: proposed
---
