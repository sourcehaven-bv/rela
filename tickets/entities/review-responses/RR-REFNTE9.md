---
id: RR-REFNTE9
type: review-response
title: Upload holds a pool connection
finding: Code and security review. Each upload ran inside a transaction and held a pool connection for up to two minutes\; concurrent uploads to a slow bucket could exhaust the pool.
severity: significant
resolution: Uploads outside Store.Tx now reserve the key in attachment_object_reservations and upload with no transaction open. TestReservationNamesKeyDuringUpload and TestExpiredReservationFailsTheWrite cover it.
status: addressed
---
