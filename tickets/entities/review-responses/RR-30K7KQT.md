---
id: RR-30K7KQT
type: review-response
title: customFS helper opened non-regular files
finding: rela's rootfs opens regular files only; the helper would open a directory or block on a FIFO.
severity: minor
resolution: The helper Lstats the name in the custom/ root and refuses anything but a regular file.
status: addressed
---
