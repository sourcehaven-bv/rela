---
id: RR-9Y7NJ6M
type: review-response
title: Ticket body disagrees with plan; existing rows unset
finding: 'Ticket still describes when: on read: and required-with-default. Existing rows without a value vanish for row-scoped roles; document a migration or audit unset rows.'
severity: minor
resolution: Ticket body follows the final design. rela acl audit rule A18 counts unset rows and the guide says to fill the property first.
status: addressed
---
