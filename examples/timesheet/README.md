# Timesheet (record grid spike)

Two `grids:` over mutable record types:

- **My week**: `hours` rows are owned by a person and carry a `project`
  field. The grid shows one person at a time and a row per project.
- **Assignments**: `assignment_hours` rows are owned by an assignment. The
  grid shows a row per assignment.

Run it with `just dev examples/timesheet`.
