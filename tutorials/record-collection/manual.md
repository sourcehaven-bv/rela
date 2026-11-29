# Tutorial: Cataloguing a Vinyl Record Collection

Record collectors keep track of more than a list of albums. One album can
exist in many pressings, you may own two copies of it, each copy has its own
condition, and the artists link to each other through influences and shared
labels. This tutorial builds a catalogue for that in rela.

## What you'll build

A project with four entity types:

| Type      | What it is                                         | Example id      |
| --------- | -------------------------------------------------- | --------------- |
| `artist`  | A musician or band                                 | `talking-heads` |
| `label`   | A record label                                     | `sire`          |
| `release` | An album, EP or single as it was published         | `REL-001`       |
| `copy`    | One physical record on your shelf or on a wishlist | `COPY-001`      |

You will:

- define the schema, with condition grades and a wishlist status;
- add artists, labels, releases and copies, and link them;
- query the collection with filters;
- let rela catch mistakes with cardinality bounds and a validation rule;
- export the collection to CSV and keep its history in git.

This page is built with [rela-docs](../rela-docs.md) from the tutorial's own
project. The diagrams, field tables and screenshots come from that project, so
they always match the schema below.

## Prerequisites

- rela is installed. See [Getting Started](../getting-started.md).
- You know what entities, relations and the schema are. See
  [Concepts](../concepts.md).

## Part 1: Create the project

```bash
mkdir crates
cd crates
git init
rela init
```

`rela init` writes a starter schema. You will replace it in the next part.

## Part 2: Define the schema

Replace `schema.yaml` with:

```yaml
version: "1.0"

types:
  grade:
    values: [M, NM, VG+, VG, G+, G, P]
    descriptions:
      M: Mint, never played
      NM: Near mint
      VG+: Very good plus, light signs of play
      VG: Very good, audible surface noise
      G+: Good plus
      G: Good, plays through with noise
      P: Poor
  format:
    values: [lp, ep, single, box-set]
    default: lp
  copy_status:
    values: [owned, wanted, sold]
    default: owned

entities:
  artist:
    label: Artist
    id_type: manual
    display_property: name
    properties:
      name:
        type: string
        required: true
      country:
        type: string

  label:
    label: Label
    id_type: manual
    display_property: name
    properties:
      name:
        type: string
        required: true

  release:
    label: Release
    id_prefix: "REL-"
    id_type: sequential
    properties:
      title:
        type: string
        required: true
      year:
        type: integer
      format:
        type: format

  copy:
    label: Copy
    id_prefix: "COPY-"
    id_type: sequential
    properties:
      title:
        type: string
        required: true
      status:
        type: copy_status
      condition:
        type: grade
      paid:
        type: decimal
      shelf:
        type: string

relations:
  by:
    label: by
    from: [release]
    to: [artist]
    inverse: discography
    min_outgoing: 1

  released-on:
    label: released on
    from: [release]
    to: [label]
    inverse: catalogue
    max_outgoing: 1

  copy-of:
    label: copy of
    from: [copy]
    to: [release]
    inverse: copies
    min_outgoing: 1
    max_outgoing: 1

  influenced-by:
    label: influenced by
    from: [artist]
    to: [artist]
    inverse: influenced

validations:
  - name: owned-copy-needs-grade
    description: "A copy you own needs a condition grade"
    entity_type: copy
    when:
      - "status=owned"
    then:
      - "condition!="
    severity: warning
```

Some choices worth noting:

- **Release and copy are separate types.** A release is the album as
  published. A copy is the object you hold. This lets you own two copies of
  one album in different conditions, and put an album on your wishlist before
  you own any copy of it.
- **Artists and labels use manual ids**, such as `talking-heads`. They are
  easy to type and read in relation file names.
- **`grade` follows the usual collector scale** from Mint to Poor. The
  `descriptions` show up as help text in the web app.
- **`paid` is a `decimal`**, so prices keep their cents exactly.
- **The bounds say what must be true.** Every release has at least one
  artist, at most one label, and every copy belongs to exactly one release.

The schema as a diagram. Each box is an entity type and each arrow a relation
type:

```rela
graph{ from = "release", depth = 2, direction = "both" }
```

The fields of a copy:

```rela
typeref{ type = "copy", fields = "all" }
```

The condition grades:

```rela
values{ type = "copy", field = "condition" }
```

## Part 3: Add artists and labels

```bash
rela create artist --id talking-heads -P name="Talking Heads" -P country=US
rela create artist --id brian-eno -P name="Brian Eno" -P country=UK
rela create artist --id kraftwerk -P name="Kraftwerk" -P country=DE

rela create label --id sire -P name="Sire Records"
rela create label --id eg -P name="EG Records"
```

Record who influenced whom:

```bash
rela link talking-heads influenced-by brian-eno
rela link brian-eno influenced-by kraftwerk
```

## Part 4: Add releases

```bash
rela create release -P title="Remain in Light" -P year=1980 -P format=lp
# ✓ Created release REL-001
rela create release -P title="Another Green World" -P year=1975
# ✓ Created release REL-002
rela create release -P title="Trans-Europe Express" -P year=1977
# ✓ Created release REL-003
```

`format` defaults to `lp`, so you only set it for EPs, singles and box sets.

Link each release to its artist and label:

```bash
rela link REL-001 by talking-heads
rela link REL-001 released-on sire
rela link REL-002 by brian-eno
rela link REL-002 released-on eg
rela link REL-003 by kraftwerk
```

## Part 5: Add your copies and a wishlist

Two records you own, and one you are looking for:

```bash
rela create copy -P title="Remain in Light (1980 US first press)" \
  -P condition=VG+ -P paid=24.50 -P shelf=A3
rela create copy -P title="Another Green World (2004 reissue)" -P paid=18
rela create copy -P title="Trans-Europe Express (any press)" -P status=wanted

rela link COPY-001 copy-of REL-001
rela link COPY-002 copy-of REL-002
rela link COPY-003 copy-of REL-003
```

```rela
create("artist", { id = "talking-heads", name = "Talking Heads", country = "US" })
create("artist", { id = "brian-eno", name = "Brian Eno", country = "UK" })
create("artist", { id = "kraftwerk", name = "Kraftwerk", country = "DE" })
create("label", { id = "sire", name = "Sire Records" })
create("label", { id = "eg", name = "EG Records" })
link("talking-heads", "influenced-by", "brian-eno")
link("brian-eno", "influenced-by", "kraftwerk")
create("release", { id = "REL-001", title = "Remain in Light", year = 1980, format = "lp" })
create("release", { id = "REL-002", title = "Another Green World", year = 1975, format = "lp" })
create("release", { id = "REL-003", title = "Trans-Europe Express", year = 1977, format = "lp" })
link("REL-001", "by", "talking-heads")
link("REL-001", "released-on", "sire")
link("REL-002", "by", "brian-eno")
link("REL-002", "released-on", "eg")
link("REL-003", "by", "kraftwerk")
create("copy", { id = "COPY-001", title = "Remain in Light (1980 US first press)",
  status = "owned", condition = "VG+", paid = 24.50, shelf = "A3" })
create("copy", { id = "COPY-002", title = "Another Green World (2004 reissue)",
  status = "owned", paid = 18, shelf = "A3" })
create("copy", { id = "COPY-003", title = "Trans-Europe Express (any press)", status = "wanted" })
link("COPY-001", "copy-of", "REL-001")
link("COPY-002", "copy-of", "REL-002")
link("COPY-003", "copy-of", "REL-003")
shows{ type = "copy", exactly = { "COPY-001", "COPY-002", "COPY-003" } }
```

The collection now holds `rela count{ type = "copy" }` copies of
`rela count{ type = "release" }` releases by `rela count{ type = "artist" }`
artists.

`-P` splits its value on commas, so keep commas out of values or escape them
as `\,`.

## Part 6: Browse the collection

### In the web app

A `data-entry.yaml` puts lists, a board and forms on the same data.
Download [the tutorial's
data-entry.yaml](https://github.com/Sourcehaven-BV/rela/blob/develop/tutorials/record-collection/project/data-entry.yaml)
into your project folder. Start the server in the project folder and open
<http://localhost:8080>:

```bash
rela-server -project .
```

The shelf list shows the copies you own:

```rela
screenshot{ view = "list", list = "shelf", as = "collector",
  out = "record-shelf.png", alt = "The On the shelf list with two copies" }
```

The board groups every copy by status. Drag a card from Wanted to Owned when
you buy the record:

```rela
screenshot{ view = "kanban", list = "copies", as = "collector",
  out = "record-board.png", alt = "The copies board with Wanted, Owned and Sold columns" }
```

Open a copy to edit it. The form follows the schema: the grade is a choice
from the enum, and the release is a required link:

```rela
screenshot{ view = "form", type = "copy", entity = "COPY-001", form = "edit_copy", as = "collector",
  arrows = {
    { at = "condition", kind = "box" },
    { at = "paid", text = "a decimal price" },
  },
  out = "record-copy-form.png", alt = "The edit form of one copy" }
```

### From the command line

List every copy:

```bash
rela list copies
```

```text
 ID        TYPE  TITLE                                  STATUS
 COPY-001  copy  Remain in Light (1980 US first press)  owned
 COPY-002  copy  Another Green World (2004 reissue)     owned
 COPY-003  copy  Trans-Europe Express (any press)       wanted
```

Show only the wishlist:

```bash
rela list copies --filter "entity.status == 'wanted'"
```

Find releases from before 1979, oldest first:

```bash
rela list releases --filter "entity.year < 1979" --sort year
```

Show one copy with its links:

```bash
rela show COPY-001
```

```text
COPY-001 (copy)
────────────────────────────────────────────────────────────
Title:  Remain in Light (1980 US first press)
Status: owned
shelf: A3
condition: VG+
paid: 24.50

Relations:
  → COPY-001 copy-of REL-001
```

## Part 7: Follow the links

The links you made, drawn from the data:

```rela
graph{ from = "talking-heads", depth = 3, direction = "both" }
```

How does Talking Heads connect to Kraftwerk?

```bash
rela trace path talking-heads kraftwerk
```

```text
talking-heads (artist)
  │ influenced-by
  ▼
brian-eno (artist)
  │ influenced-by
  ▼
kraftwerk (artist)
```

What points at Kraftwerk: their releases, and the artists they influenced?

```bash
rela trace to kraftwerk
```

`rela trace from talking-heads` walks outward instead: from the artist to
their influences, their releases, the labels, and the copies on your shelf.

## Part 8: Let rela catch mistakes

### A missing grade

You did not grade the reissue of *Another Green World*. The validation rule
catches it:

```bash
rela analyze validations
```

```text
⚠ A copy you own needs a condition grade (1):
  COPY-002: Another Green World (2004 reissue)
```

Grade it, and the warning is gone:

```bash
rela update COPY-002 -P condition=NM
rela analyze validations
# ✓ All 1 validation rules passed
```

### A release without an artist

Add a release and forget to link it:

```bash
rela create release -P title="Fear of Music" -P year=1979
rela analyze cardinality
```

```text
⚠ REL-004 must have at least 1 'by' relation(s), has 0
```

`rela analyze orphans` lists it too, because it has no links at all. Fix it:

```bash
rela link REL-004 by talking-heads
rela link REL-004 released-on sire
```

### A copy of two albums

A copy is one record, so `copy-of` allows one link. rela refuses a second:

```bash
rela link COPY-001 copy-of REL-002
```

```text
relation "copy-of" allows at most 1 edge(s) per entity (max_outgoing), and COPY-001 has no room for another
```

## Part 9: Cross an item off the wishlist

You found *Trans-Europe Express* at a record fair. Update the copy:

```bash
rela update COPY-003 -P status=owned -P condition=VG -P paid=30 -P shelf=A4
```

What did you pay more than 20 for, most expensive first?

```bash
rela list copies --filter "entity.status == 'owned' and entity.paid > 20" \
  --sort paid --desc
```

## Part 10: Export and history

Export the copies to CSV for a spreadsheet or an insurance list:

```bash
rela export copy -f csv
```

```text
id,type,title,status,condition,paid,shelf
COPY-001,copy,Remain in Light (1980 US first press),owned,VG+,24.50,A3
COPY-002,copy,Another Green World (2004 reissue),owned,NM,18,
COPY-003,copy,Trans-Europe Express (any press),owned,VG,30,A4
```

Every entity and relation is a markdown file, so git keeps the history:

```bash
git add -A
git commit -m "Catalogue the first crate"
git log --stat
```

## Summary

You modelled a collection with four entity types and four relation types, and
used the schema to keep it consistent:

| Feature          | Where you used it                                     |
| ---------------- | ----------------------------------------------------- |
| Custom enums     | Condition grades, formats, copy status                |
| Manual ids       | Artists and labels                                    |
| Decimal values   | Prices paid                                           |
| Cardinality      | Every release has an artist; a copy has one release   |
| Validation rules | Owned copies must be graded                           |
| Filters and sort | Wishlist, early releases, expensive buys              |
| Tracing          | Influence chains between artists                      |
| Export           | CSV of the collection                                 |

## Next steps

- Put forms, lists and a wishlist board on top of the same data with the
  [Data Entry Web App](../data-entry.md).
- Add a photo of each sleeve with a `file` property. See the
  [Schema Reference](../schema.md).
- Track the copy's life from `wanted` to `owned` to `sold` with
  [Flows](../flows.md).
- Ask an AI assistant about your collection through the
  [MCP Server](../mcp-server.md).
