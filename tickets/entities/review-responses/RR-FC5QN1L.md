---
id: RR-FC5QN1L
type: review-response
title: sqlite builder cannot tell which probe failed to render
finding: sqlitestore's sqlBuilder sets one unsafe flag for the whole builder. Rendering every probe into a shared builder cannot tell which probe the builder could not render, and a failed render leaves its args behind.
severity: significant
resolution: 'Plan: render each probe in its own trial builder first. Probes that render go into the shared statement; the rest use the naive answer.'
status: addressed
---
