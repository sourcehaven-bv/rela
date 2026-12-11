---
id: RR-O1RU2JI
type: review-response
title: Browser constructor checks the UI it does not own
finding: docscapture.New calls dataentry.CheckEmbeddedSPA while the UI arrives separately through WithUI.
severity: minor
reason: Both ship together from the UI module; in rela-deck one binary supplies both. Revisit if a second UI pairs with this browser.
status: deferred
---
