---
id: SCN-course-curriculum
type: scenario
title: "Scenario: Course Curriculum"
status: published
domain: education
summary: "Course curriculum with outcomes, lessons and assessments"
---

## Background

A school or training team designs courses around learning outcomes. An outcome
states what a student can do after the course, such as "clean a raw dataset".
Each outcome should be taught in one or more lessons and tested by one or more
assessments.

In practice the curriculum lives in syllabus documents, spreadsheets and the
learning platform. Nobody can see at a glance which outcome is taught where, or
which outcome is never tested. Accreditation reviews then take weeks of manual
cross-checking.

The core challenge is **traceability**. A reviewer wants to follow an outcome
to the lessons that teach it and the assessments that test it. A teacher wants
to know which outcomes a change to one lesson affects.

## Context

A curriculum has several connected layers:

1. **Learning outcomes**: what a student can do at the end. Outcomes can build
   on each other.
2. **Courses**: a unit of study with credits, aimed at a set of outcomes.
3. **Modules**: the blocks of a course, often one per week.
4. **Lessons**: the sessions inside a module.
5. **Assessments**: exams, quizzes and projects that test outcomes.
6. **Teachers**: the people who teach courses and lessons.

The links between these layers matter most:

- A course is made up of modules, and a module is made up of lessons.
- A lesson covers one or more outcomes, and an outcome is covered by many
  lessons.
- An assessment tests one or more outcomes, and an outcome can be tested by
  many assessments.
- Every outcome must be tested at least once.

## Goals

### Primary Goals

1. **Coverage**: show for every outcome which lessons teach it and which
   assessments test it.
2. **Traceability**: follow any assessment back to the outcomes it tests and
   the lessons that prepare students for it.
3. **Gap analysis**: find outcomes that are never assessed, outcomes that are
   never taught, and modules without lessons.
4. **Living curriculum**: keep the curriculum current as courses change, rather
   than a syllabus that goes stale.

### Secondary Goals

1. **Curriculum map**: generate the outcome-by-course matrix that accreditation
   bodies ask for.
2. **Impact analysis**: before you drop a lesson, see which outcomes lose
   coverage.
3. **Teaching load**: list the courses and lessons per teacher.
4. **Version history**: Git records the content of every edit. The
   [audit log](../audit-log.md) records who made it and with which tool.

## Proposed Schema

```yaml
version: "1.0"
namespace: "https://example.org/ontology/curriculum#"

types:
  status:
    values: [draft, active, under_review, retired]
    default: draft

  bloom_level:
    values: [remember, understand, apply, analyze, evaluate, create]

  assessment_kind:
    values: [exam, quiz, project, presentation, portfolio]

entities:
  outcome:
    label: Learning Outcome
    aliases: [lo]
    id_type: sequential
    id_prefix: "LO-"
    properties:
      title:
        type: string
        required: true
      level:
        type: bloom_level
      status:
        type: status

  course:
    label: Course
    aliases: [crs]
    id_type: sequential
    id_prefix: "CRS-"
    properties:
      title:
        type: string
        required: true
      credits:
        type: integer
      term:
        type: string
      status:
        type: status

  module:
    label: Module
    aliases: [mod]
    id_type: sequential
    id_prefix: "MOD-"
    properties:
      title:
        type: string
        required: true
      week:
        type: integer
      status:
        type: status

  lesson:
    label: Lesson
    aliases: [les]
    id_type: sequential
    id_prefix: "LES-"
    properties:
      title:
        type: string
        required: true
      duration_minutes:
        type: integer
      status:
        type: status

  assessment:
    label: Assessment
    aliases: [asm]
    id_type: sequential
    id_prefix: "ASM-"
    properties:
      title:
        type: string
        required: true
      kind:
        type: assessment_kind
      weight:
        type: integer # Percentage of the final grade
      status:
        type: status

  teacher:
    label: Teacher
    aliases: [tch]
    id_type: sequential
    id_prefix: "TCH-"
    properties:
      title:
        type: string
        required: true
      email:
        type: string

relations:
  # Structure
  hasModule:
    label: has module
    description: A course is made up of modules
    from: [course]
    to: [module]
    min_outgoing: 1 # Every course needs at least one module
    inverse: moduleOf

  hasLesson:
    label: has lesson
    description: A module is made up of lessons
    from: [module]
    to: [lesson]
    min_outgoing: 1 # Every module needs at least one lesson
    inverse: lessonOf

  # Outcomes
  targets:
    label: targets
    description: A course aims at a learning outcome
    from: [course]
    to: [outcome]
    inverse: targetedBy

  covers:
    label: covers
    description: A lesson teaches toward a learning outcome
    from: [lesson]
    to: [outcome]
    inverse: coveredBy

  assesses:
    label: assesses
    description: An assessment measures a learning outcome
    from: [assessment]
    to: [outcome]
    min_incoming: 1 # Every outcome must be assessed at least once
    inverse: assessedBy

  assessmentOf:
    label: assessment of
    description: An assessment belongs to a course
    from: [assessment]
    to: [course]
    inverse: hasAssessment

  buildsOn:
    label: builds on
    description: An outcome needs another outcome first
    from: [outcome]
    to: [outcome]
    inverse: prerequisiteFor

  # People
  teaches:
    label: teaches
    from: [teacher]
    to: [course, lesson]
    inverse: taughtBy

validations:
  - name: active-assessment-needs-weight
    description: "An active assessment must have a weight"
    entity_type: assessment
    when:
      - "status=active"
    then:
      - "weight!="
    severity: error

  - name: active-lesson-needs-duration
    description: "An active lesson should have a duration"
    entity_type: lesson
    when:
      - "status=active"
    then:
      - "duration_minutes!="
    severity: warning
```

`covers` and `assesses` are many-to-many. One lesson can cover several
outcomes, and one outcome can be covered by several lessons. The
`min_outgoing` and `min_incoming` bounds turn the two gap questions into
cardinality checks.

## Example Data

Create a course with two modules, one lesson, two outcomes and two
assessments:

```bash
rela create course -P title="Introduction to Data Science" -P credits=5 -s active
rela create module -P title="Working with tables" -P week=2 -s active
rela create module -P title="Visualising data" -P week=3
rela create lesson -P title="Filtering and grouping rows" -P duration_minutes=90 -s active
rela create outcome -P title="Clean a raw dataset" -P level=apply
rela create outcome -P title="Choose a fitting chart for a question" -P level=evaluate
rela create assessment -P title="Week 2 lab: tidy the census data" -P kind=project -P weight=20 -s active
rela create assessment -P title="Final exam" -P kind=exam -s active
rela create teacher -P title="Dana Smit"
```

Then link them:

```bash
rela link CRS-001 hasModule MOD-001
rela link CRS-001 hasModule MOD-002
rela link MOD-001 hasLesson LES-001
rela link CRS-001 targets LO-001
rela link CRS-001 targets LO-002
rela link LES-001 covers LO-001
rela link ASM-001 assesses LO-001
rela link ASM-001 assessmentOf CRS-001
rela link ASM-002 assessmentOf CRS-001
rela link LO-002 buildsOn LO-001
rela link TCH-001 teaches CRS-001
```

## Example Traceability Chain

```text
Course: Introduction to Data Science (CRS-001)
    ↓ hasModule
Module: Working with tables (MOD-001)
    ↓ hasLesson
Lesson: Filtering and grouping rows (LES-001)
    ↓ covers
Outcome: Clean a raw dataset (LO-001)
    ↑ assesses
Assessment: Week 2 lab: tidy the census data (ASM-001)
```

`rela trace path` finds this chain for you:

```console
$ rela trace path LES-001 ASM-001
Path: LES-001 → ASM-001 (2 hops)

LES-001 (lesson)
  │ covers
  ▼
LO-001 (outcome)
  │ assesses
  ▼
ASM-001 (assessment)
```

## Analysis Queries

The schema bounds answer both gap questions in one command:

```console
$ rela analyze cardinality
⚠ LO-002 must have at least 1 'assessedBy' (inverse of 'assesses') relation(s), has 0
⚠ MOD-002 must have at least 1 'hasLesson' relation(s), has 0
⚠ Found 2 cardinality violations
```

The validation rules catch incomplete data:

```console
$ rela analyze validations
✗ An active assessment must have a weight (1):
  ASM-002: Final exam
✗ Found 1 errors, 0 warnings across 2 rules
```

Filters answer more specific questions:

- **Never assessed**: "Which outcome is never assessed?"

  ```bash
  rela list outcome --filter "not related(entity, 'assessedBy')"
  ```

- **Empty modules**: "Which module has no lesson?"

  ```bash
  rela list module --filter "not related(entity, 'hasLesson')"
  ```

- **Never taught**: "Which outcome is not covered by any lesson?"

  ```bash
  rela list outcome --filter "not related(entity, 'coveredBy')"
  ```

- **Tested but not taught**: "Which outcome is assessed but never covered?"

  ```bash
  rela list outcome --filter "related(entity, 'assessedBy') and not related(entity, 'coveredBy')"
  ```

- **By level**: "Which lessons cover an outcome at the apply level?"

  ```bash
  rela list lesson --filter "related(entity, 'covers', { level = 'apply' })"
  ```

- **Orphans**: "Which lessons or assessments are not linked to anything?"

  ```bash
  rela analyze orphans
  ```

## Value Proposition

| Traditional Approach                      | With Rela                                       |
| ----------------------------------------- | ----------------------------------------------- |
| Syllabus documents with no clear links    | One source of truth with explicit relations     |
| Curriculum map kept by hand in a sheet    | Map generated from outcome relations            |
| Accreditation prep takes weeks            | Instant coverage and gap queries                |
| Untested outcomes found late, if at all   | `analyze cardinality` flags them on every run   |
| Unclear impact of dropping a lesson       | Trace shows which outcomes lose coverage        |
| Version history unclear                   | Git and the audit log record every change       |
