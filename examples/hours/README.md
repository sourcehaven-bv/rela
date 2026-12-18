# Hours

Hour tracking on weekly timesheets, built on the `rows` property type. The
seed data covers the weeks of 2026-11-16 to 2026-11-30.

## Run it

The web UI is `rela-deck`, from the
[rela-deck](https://github.com/sourcehaven-bv/rela-deck) repository. With it
installed, run this from the rela repository root:

```sh
rela-deck -project examples/hours -port 8080
```

Check the project:

```sh
go run ./cmd/rela --project examples/hours analyze all
```

## Model

- `project`: a client project with an hour budget.
- `timesheet`: one person's hours on one project for one week, linked to the
  project with `for_project`. Its status goes open, submitted, approved.
- `entries` is a `rows` property on the timesheet: up to 100 rows of `date`,
  `activity` (an enum), `hours` (a decimal) and `note`. The rows are stored
  in the timesheet's own file, not as separate entities.
- `total_hours` and `entry_count` are roll-ups over those rows
  (`rollup: { rows: entries, sum: hours }` and `count: true`).

## What to try

- Timesheets: the list shows each timesheet's entry count and total hours.
- Open a timesheet and click Entries: the rows become an editable table. Add,
  remove or reorder rows; the totals update on save. A row without a date or
  hours saves with a warning that names the row.
- To approve: submitted timesheets, with the Approve action (key `a`).
- Projects in the sidebar: each project's timesheets, grouped by person.
