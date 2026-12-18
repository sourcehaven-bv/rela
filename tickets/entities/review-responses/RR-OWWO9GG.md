---
id: RR-OWWO9GG
type: review-response
title: Accepting a change shows whether a hidden entity still existed
finding: A create that the proposer made after losing access stopped being their own once a change of the same entity was accepted, but not when that entity was erased or renamed meanwhile.
severity: significant
resolution: Only an accepted create of the proposer, or a change that builds on one, ends that. TestHiddenLooksDeleted_AcceptBesideOwn compares six kinds of change.
status: addressed
---
