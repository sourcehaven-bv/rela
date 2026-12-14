---
id: BUG-TYHEMHJ
type: bug
title: 'The cost of a search grows with its text without a limit'
description: 'The search index of a project in files looks up each word of a search on its own, also a repeated one, and each index word that a wildcard stands for. Neither number had a limit. A list with several types also ran the search once per type.'
priority: medium
effort: s
why1: 'The index search built one lookup per word of the text.'
why2: 'A repeated word was looked up again, and a wildcard was expanded to every word it matches.'
why3: 'The text was seen as short input of a person, and no caller limited it.'
why4: 'PostgreSQL and SQLite match the text as a whole, so their cost does not grow with its words, and tests there show nothing.'
why5: 'No rule asked for a limit on the work that one search causes.'
prevention: 'search.Terms gives each backend the same limit on the words, and the index search limits the wildcards in the text. A request shares one search over its types. Tests pin all three.'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Description

A search text could hold any number of words and wildcards.

## Fix

A repeated word counts once. A search has at most 50 different words and five
words with a wildcard, with rules on their length and letters. The limits depend
on the text only, so they tell nothing about the rows. A search over a limit is
refused with an error, and over HTTP with `400`, because leaving words out would
change the result. A request runs one search for all its types. Fixed in
TKT-6N63RJ1.

Found in the review of TKT-6N63RJ1.
