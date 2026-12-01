# Record grid

Hour keeping with two `grids:` over mutable record types:

- **My week**: `hours` rows are owned by a person and carry a `project`
  field. The grid shows one person at a time and a row per project.
- **Assignments**: `assignment_hours` rows are owned by an assignment. The
  grid shows a row per assignment.

Hours here are records: append-only rows owned by an entity, which a grid
edits a cell at a time. See the data-entry guide, section Grids.

Run it with `just dev examples/record-grid`.
