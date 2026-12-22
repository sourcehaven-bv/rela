---
id: RR-CW9K1FN
type: review-response
title: A unique property with a NUL still answers 500 on Postgres
finding: The unique check sent the value to the database before the store could refuse it.
severity: significant
resolution: The check skips a value that no store can hold, and the store then refuses the write.
status: addressed
---
