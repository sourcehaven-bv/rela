---
id: RR-KXN0MJ8
type: review-response
title: Count summary forces the whole-set Go path
finding: needsEveryRow pushed any summary, even count, onto the list Go path, loading every row of the type on the request path and on live rounds, while count is the store's group total.
severity: significant
resolution: count is answered from HeaderGroup.Total and keeps the grouped read; only other summaries and relation keys need every row. TestQueryBudget_GroupedCountSummaryIsOneRead and its sqlite twin pin it.
status: addressed
---
