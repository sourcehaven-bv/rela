# Tutorial: Hybrid Project Management with Rela

This tutorial walks you through implementing a complete project
management documentation system using rela. You'll learn how to track goals,
features, tasks, decisions, risks, and stakeholders with full traceability
across all project artifacts.

## What You'll Build

By the end of this tutorial, you'll have a functioning project management
system with:

- Strategic goals linked to measurable outcomes
- Epics and features decomposed from goals
- Tasks implementing features with dependency tracking
- Decisions with context, rationale, and impact tracing
- Risks linked to what they threaten
- Stakeholders mapped to what they care about
- Retrospectives producing tracked improvements
- Analysis tools to identify gaps and assess impact

## Prerequisites

- rela installed (`go install github.com/Sourcehaven-BV/rela/cmd/rela@latest`)
- Basic familiarity with rela concepts (see [Concepts](../concepts.md))

## Part 1: Project Setup

### Initialize the Project

```bash
mkdir my-project
cd my-project
rela init
```

### Create the First Schema

The schema describes the kinds of things you track and how they connect.
You start small and add types as the tutorial goes on. Each part shows the
YAML to add.

Replace the default `schema.yaml` with this first version. It defines four
types: goals, epics, features and tasks. A goal is a business outcome. An
epic is a large body of work. A feature is one deliverable inside an epic.
A task is a piece of work that implements a feature.

```yaml
version: "1.0"

types:
  status:
    values: [draft, active, on_hold, completed, cancelled]
    default: draft

  priority:
    values: [critical, high, medium, low]

  work_status:
    values: [backlog, ready, in_progress, review, done, blocked]
    default: backlog

entities:
  goal:
    label: Goal
    aliases: [obj, okr]
    id_prefixes: ["GOAL-", "OKR-"]
    id_type: sequential
    properties:
      title:
        type: string
        required: true
      description:
        type: string
      success_criteria:
        type: string
      target_date:
        type: date
      owner:
        type: string
      status:
        type: status
      priority:
        type: priority

  epic:
    label: Epic
    aliases: [ep]
    id_prefix: "EPIC-"
    id_type: sequential
    properties:
      title:
        type: string
        required: true
      description:
        type: string
      target_release:
        type: string
      status:
        type: status
      priority:
        type: priority

  feature:
    label: Feature
    aliases: [feat]
    id_prefix: "FEAT-"
    id_type: sequential
    properties:
      title:
        type: string
        required: true
      description:
        type: string
      acceptance_criteria:
        type: string
      status:
        type: work_status
      priority:
        type: priority
      estimate:
        type: string

  task:
    label: Task
    aliases: [tsk]
    id_prefix: "TASK-"
    id_type: sequential
    properties:
      title:
        type: string
        required: true
      description:
        type: string
      assignee:
        type: string
      status:
        type: work_status
      estimate:
        type: string
      actual:
        type: string

relations:
  contributesTo:
    label: contributes to
    description: Lower-level items contribute to higher-level goals
    from: [epic, feature]
    to: [goal]
    inverse: achievedThrough

  partOfEpic:
    label: part of epic
    description: A feature belongs to an epic
    from: [feature]
    to: [epic]
    inverse: contains

  implementedBy:
    label: implemented by
    description: A feature is implemented by tasks
    from: [feature]
    to: [task]
    inverse: implements

  subtaskOf:
    label: subtask of
    description: A task is a subtask of another
    from: [task]
    to: [task]
    inverse: hasSubtask

  dependsOn:
    label: depends on
    description: Work depends on other work being completed
    from: [task, feature, epic]
    to: [task, feature]
    inverse: dependencyOf
```

The `types:` section defines enums, which are fixed lists of values. A
property such as `status: { type: work_status }` only accepts a value from
that list. A `date` property only accepts a date in the ISO format
`YYYY-MM-DD`, such as `2024-12-31`.

In the finished schema, a feature connects to these types:

```rela
graph{ from = "feature", depth = 1, direction = "both" }
```

Tasks, features and epics share one workflow:

```rela
values{ type = "task", field = "status" }
```

## Part 2: Setting Up Strategic Goals

Every project should start with clear goals. Let's create a few strategic
goals for an example e-commerce platform modernization project.

### Create Your First Goal

```bash
rela create goal -P title="Increase customer retention by 15%"
```

This creates `entities/goals/GOAL-001.md`. Let's add more detail:

```bash
rela update GOAL-001 \
  -P "description=Reduce churn and increase repeat purchases through improved user experience" \
  -P "success_criteria=Customer retention rate improves from 45% to 60% YoY" \
  -P "target_date=2024-12-31" \
  -P "priority=critical" \
  -P "status=active"
```

### Create Additional Goals

```bash
rela create goal -P title="Reduce time-to-market by 30%"
rela update GOAL-002 \
  -P "description=Accelerate feature delivery through improved tooling and processes" \
  -P "success_criteria=Average feature cycle time drops from 6 weeks to 4 weeks" \
  -P "target_date=2024-09-30" \
  -P "priority=high" \
  -P "status=active"

rela create goal -P title="Achieve 99.9% platform uptime"
rela update GOAL-003 \
  -P "description=Improve reliability to support business growth" \
  -P "success_criteria=Monthly uptime consistently exceeds 99.9%" \
  -P "target_date=2024-06-30" \
  -P "priority=high" \
  -P "status=active"
```

### View Your Goals

```bash
rela list goal
```

You can also browse them in the web app. See
[Part 10](#part-10-using-the-web-app).

## Part 3: Creating the Planning Layer

### Create Epics

Epics are large bodies of work that contribute to goals:

```bash
rela create epic -P title="Self-service Account Management"
rela update EPIC-001 \
  -P "description=Enable customers to manage their accounts without support intervention" \
  -P "target_release=v2.0" \
  -P "priority=high" \
  -P "status=active"

rela create epic -P title="Mobile App Redesign"
rela update EPIC-002 \
  -P "description=Complete redesign of mobile shopping experience" \
  -P "target_release=v2.1" \
  -P "priority=high" \
  -P "status=active"

rela create epic -P title="Infrastructure Reliability"
rela update EPIC-003 \
  -P "description=Improve system reliability through better monitoring and redundancy" \
  -P "target_release=v2.0" \
  -P "priority=critical" \
  -P "status=active"
```

### Link Epics to Goals

```bash
rela link EPIC-001 contributesTo GOAL-001
rela link EPIC-002 contributesTo GOAL-001
rela link EPIC-003 contributesTo GOAL-003
```

### Create Features

Features are specific deliverables within an epic:

```bash
# Self-service account features
rela create feature -P title="Password Reset Flow"
rela update FEAT-001 \
  -P "description=Allow users to reset passwords via email or SMS" \
  -P "acceptance_criteria=Users can reset password within 2 minutes" \
  -P "estimate=5 points" \
  -P "priority=high" \
  -P "status=ready"

rela create feature -P title="Profile Management"
rela update FEAT-002 \
  -P "description=Users can update profile info\, preferences\, and communication settings" \
  -P "estimate=8 points" \
  -P "priority=medium" \
  -P "status=backlog"

rela create feature -P title="Order History Dashboard"
rela update FEAT-003 \
  -P "description=View past orders with filtering and search" \
  -P "estimate=8 points" \
  -P "priority=medium" \
  -P "status=backlog"

# Mobile app features
rela create feature -P title="Mobile Checkout Redesign"
rela update FEAT-004 \
  -P "description=Streamlined mobile checkout with Apple Pay and Google Pay" \
  -P "estimate=13 points" \
  -P "priority=high" \
  -P "status=backlog"

# Infrastructure features
rela create feature -P title="Automated Failover"
rela update FEAT-005 \
  -P "description=Automatic failover to backup systems on primary failure" \
  -P "estimate=13 points" \
  -P "priority=critical" \
  -P "status=in_progress"
```

### Link Features to Epics

```bash
rela link FEAT-001 partOfEpic EPIC-001
rela link FEAT-002 partOfEpic EPIC-001
rela link FEAT-003 partOfEpic EPIC-001
rela link FEAT-004 partOfEpic EPIC-002
rela link FEAT-005 partOfEpic EPIC-003
```

### Create Milestones

A milestone is a dated checkpoint. Add the milestone type and the `targetedFor` relation to `schema.yaml`.

Add this at the end of the `entities:` section:

```yaml
  milestone:
    label: Milestone
    aliases: [ms]
    id_prefix: "MS-"
    id_type: sequential
    properties:
      title:
        type: string
        required: true
      target_date:
        type: date
      actual_date:
        type: date
      status:
        type: status
```

Add this at the end of the `relations:` section:

```yaml
  targetedFor:
    label: targeted for
    description: Work is targeted for a milestone
    from: [feature, epic]
    to: [milestone]
    inverse: includes
```

Then create the milestones:

```bash
rela create milestone -P title="Phase 1: Foundation"
rela update MS-001 \
  -P "target_date=2024-03-31" \
  -P "status=active"

rela create milestone -P title="Phase 2: Self-Service Launch"
rela update MS-002 \
  -P "target_date=2024-06-30" \
  -P "status=draft"

rela create milestone -P title="Phase 3: Mobile Relaunch"
rela update MS-003 \
  -P "target_date=2024-09-30" \
  -P "status=draft"
```

### Link Features to Milestones

```bash
rela link FEAT-005 targetedFor MS-001
rela link FEAT-001 targetedFor MS-002
rela link FEAT-002 targetedFor MS-002
rela link FEAT-003 targetedFor MS-002
rela link FEAT-004 targetedFor MS-003
```

## Part 4: Execution Layer - Tasks and Bugs

### Create Tasks

```bash
# Tasks for Password Reset Flow
rela create task -P title="Implement email verification service"
rela update TASK-001 \
  -P "description=Build service to send and verify email tokens" \
  -P "assignee=alice@example.com" \
  -P "estimate=2 days" \
  -P "status=in_progress"

rela create task -P title="Create password reset UI"
rela update TASK-002 \
  -P "description=Frontend forms for password reset flow" \
  -P "assignee=bob@example.com" \
  -P "estimate=3 days" \
  -P "status=ready"

rela create task -P title="Add SMS verification option"
rela update TASK-003 \
  -P "description=Integrate Twilio for SMS-based verification" \
  -P "assignee=alice@example.com" \
  -P "estimate=2 days" \
  -P "status=backlog"

# Tasks for Automated Failover
rela create task -P title="Set up health check endpoints"
rela update TASK-004 \
  -P "description=Add /health endpoints to all services" \
  -P "assignee=charlie@example.com" \
  -P "estimate=1 day" \
  -P "status=done"

rela create task -P title="Configure load balancer failover"
rela update TASK-005 \
  -P "description=Set up automatic failover in AWS ALB" \
  -P "assignee=charlie@example.com" \
  -P "estimate=2 days" \
  -P "status=in_progress"

rela create task -P title="Implement database replication"
rela update TASK-006 \
  -P "description=Set up PostgreSQL streaming replication" \
  -P "assignee=charlie@example.com" \
  -P "estimate=3 days" \
  -P "status=ready"
```

### Link Tasks to Features

```bash
rela link FEAT-001 implementedBy TASK-001
rela link FEAT-001 implementedBy TASK-002
rela link FEAT-001 implementedBy TASK-003
rela link FEAT-005 implementedBy TASK-004
rela link FEAT-005 implementedBy TASK-005
rela link FEAT-005 implementedBy TASK-006
```

### Create Dependencies

```bash
# TASK-002 depends on TASK-001 (need email service before UI)
rela link TASK-002 dependsOn TASK-001

# TASK-003 depends on TASK-001 (reuse verification patterns)
rela link TASK-003 dependsOn TASK-001

# TASK-005 depends on TASK-004 (need health checks before failover)
rela link TASK-005 dependsOn TASK-004

# TASK-006 depends on TASK-005 (database after load balancer)
rela link TASK-006 dependsOn TASK-005
```

### Track a Bug

Add the bug type and the `fixes` relation to `schema.yaml`.

Add this at the end of the `entities:` section:

```yaml
  bug:
    label: Bug
    aliases: [bug]
    id_prefix: "BUG-"
    id_type: sequential
    properties:
      title:
        type: string
        required: true
      description:
        type: string
      severity:
        type: enum
        values: [blocker, critical, major, minor, trivial]
      found_in:
        type: string
      assignee:
        type: string
      status:
        type: work_status
```

Add this at the end of the `relations:` section:

```yaml
  fixes:
    label: fixes
    description: A task fixes a bug
    from: [task]
    to: [bug]
    inverse: fixedBy
```

Then record the bug and the task that fixes it:

```bash
rela create bug -P title="Password reset emails marked as spam"
rela update BUG-001 \
  -P "description=Reset emails going to spam folder for Gmail users" \
  -P "severity=major" \
  -P "found_in=v1.9.2" \
  -P "assignee=alice@example.com" \
  -P "status=in_progress"

# Create a fix task
rela create task -P title="Fix email deliverability issues"
rela update TASK-007 \
  -P "description=Configure SPF\, DKIM\, and DMARC records" \
  -P "assignee=alice@example.com" \
  -P "estimate=1 day" \
  -P "status=in_progress"

rela link TASK-007 fixes BUG-001
```

## Part 5: Decision Management

### Record an Architectural Decision

A decision records a choice, why you made it and what it changes. Add the decision type and its relations to `schema.yaml`.

Add this at the end of the `types:` section:

```yaml
  decision_status:
    values: [proposed, evaluating, decided, superseded, reversed]
    default: proposed
```

Add this at the end of the `entities:` section:

```yaml
  decision:
    label: Decision
    aliases: [dec]
    id_prefix: "DEC-"
    id_type: sequential
    properties:
      title:
        type: string
        required: true
      context:
        type: string
      options_considered:
        type: string
      chosen_option:
        type: string
      rationale:
        type: string
      consequences:
        type: string
      decided_by:
        type: string
      decided_date:
        type: date
      status:
        type: decision_status
```

Add this at the end of the `relations:` section:

```yaml
  affects:
    label: affects
    description: A decision affects work items
    from: [decision]
    to: [feature, epic, task]
    inverse: affectedBy

  supersedes:
    label: supersedes
    description: A decision supersedes a previous decision
    from: [decision]
    to: [decision]
    inverse: supersededBy
```

Then record the decision:

```bash
rela create decision -P title="Use GraphQL for Mobile API"
rela update DEC-001 \
  -P "context=Mobile app needs efficient data fetching with bandwidth constraints" \
  -P "options_considered=1. REST API\, 2. GraphQL\, 3. gRPC" \
  -P "chosen_option=GraphQL" \
  -P "rationale=Allows mobile to request exactly needed fields\, reducing bandwidth by ~40%" \
  -P "consequences=Team needs GraphQL training; adds complexity to backend" \
  -P "decided_by=Architecture Team" \
  -P "decided_date=2024-01-15" \
  -P "status=decided"
```

### Link Decision to Affected Items

```bash
rela link DEC-001 affects FEAT-004
rela link DEC-001 affects EPIC-002
```

### Another Decision Example

```bash
rela create decision -P title="Adopt Kubernetes for container orchestration"
rela update DEC-002 \
  -P "context=Need container orchestration for microservices deployment" \
  -P "options_considered=1. Docker Swarm\, 2. Kubernetes\, 3. ECS" \
  -P "chosen_option=Kubernetes (EKS)" \
  -P "rationale=Industry standard\, strong ecosystem\, team has experience" \
  -P "consequences=Higher infrastructure cost; need to manage cluster" \
  -P "decided_by=Platform Team" \
  -P "decided_date=2024-01-20" \
  -P "status=decided"

rela link DEC-002 affects FEAT-005
rela link DEC-002 affects EPIC-003
```

## Part 6: Risk Management

### Identify Risks

A risk is something that may go wrong. An issue is a risk that did go wrong. Add
both types and their relations to `schema.yaml`. The `blockedBy` relation is
added here too, because work can be blocked by a risk or an issue.

Add this at the end of the `types:` section:

```yaml
  risk_status:
    values: [identified, analyzing, mitigating, accepted, resolved, occurred]
    default: identified

  likelihood:
    values: [almost_certain, likely, possible, unlikely, rare]

  impact:
    values: [severe, major, moderate, minor, negligible]
```

Add this at the end of the `entities:` section:

```yaml
  risk:
    label: Risk
    aliases: [rsk]
    id_prefix: "RISK-"
    id_type: sequential
    properties:
      title:
        type: string
        required: true
      description:
        type: string
      likelihood:
        type: likelihood
      impact:
        type: impact
      exposure:
        type: priority
      mitigation_strategy:
        type: string
      contingency_plan:
        type: string
      owner:
        type: string
      status:
        type: risk_status

  issue:
    label: Issue
    aliases: [iss]
    id_prefix: "ISS-"
    id_type: sequential
    properties:
      title:
        type: string
        required: true
      description:
        type: string
      impact:
        type: string
      resolution:
        type: string
      owner:
        type: string
      status:
        type: enum
        values: [open, investigating, resolving, resolved, accepted]
      raised_date:
        type: date
      resolved_date:
        type: date
```

Add this at the end of the `relations:` section:

```yaml
  threatens:
    label: threatens
    description: A risk threatens a goal, epic, feature or milestone
    from: [risk]
    to: [goal, epic, feature, milestone]
    inverse: threatenedBy

  mitigatedBy:
    label: mitigated by
    description: A risk is mitigated by a task or decision
    from: [risk]
    to: [task, decision]
    inverse: mitigates

  becameIssue:
    label: became issue
    description: A risk materialized into an issue
    from: [risk]
    to: [issue]
    inverse: originatedFrom

  resolvedBy:
    label: resolved by
    description: An issue is resolved by a task or decision
    from: [issue]
    to: [task, decision]
    inverse: resolves

  blockedBy:
    label: blocked by
    description: Work is blocked by other work or issues
    from: [task, feature, epic]
    to: [task, feature, issue, risk]
    inverse: blocks
```

Then record the risks:

```bash
rela create risk -P title="Third-party Payment Provider API Changes"
rela update RISK-001 \
  -P "description=Payment provider may deprecate current API version" \
  -P "likelihood=likely" \
  -P "impact=major" \
  -P "exposure=high" \
  -P "mitigation_strategy=Abstract payment integration; monitor deprecation notices" \
  -P "contingency_plan=Maintain ability to switch providers within 2 weeks" \
  -P "owner=alice@example.com" \
  -P "status=mitigating"

rela create risk -P title="Key Team Member Departure"
rela update RISK-002 \
  -P "description=Single point of failure in infrastructure knowledge" \
  -P "likelihood=possible" \
  -P "impact=major" \
  -P "exposure=medium" \
  -P "mitigation_strategy=Document all systems; cross-train team members" \
  -P "owner=bob@example.com" \
  -P "status=mitigating"

rela create risk -P title="Mobile App Store Rejection"
rela update RISK-003 \
  -P "description=App updates may be rejected by Apple/Google" \
  -P "likelihood=possible" \
  -P "impact=moderate" \
  -P "exposure=medium" \
  -P "mitigation_strategy=Follow guidelines strictly; pre-submit review" \
  -P "owner=bob@example.com" \
  -P "status=identified"
```

### Link Risks to What They Threaten

```bash
rela link RISK-001 threatens FEAT-004
rela link RISK-001 threatens MS-003
rela link RISK-002 threatens FEAT-005
rela link RISK-002 threatens GOAL-003
rela link RISK-003 threatens EPIC-002
rela link RISK-003 threatens MS-003
```

### Create Mitigation Tasks

```bash
rela create task -P title="Create payment provider abstraction layer"
rela update TASK-008 \
  -P "description=Build adapter pattern for payment integrations" \
  -P "assignee=alice@example.com" \
  -P "estimate=3 days" \
  -P "status=ready"

rela link RISK-001 mitigatedBy TASK-008
```

### When a Risk Becomes an Issue

```bash
# Risk materialized!
rela create issue -P title="Payment API v2 Sunset Announced"
rela update ISS-001 \
  -P "description=Payment provider announced v2 API end-of-life in 6 months" \
  -P "impact=Must migrate before deadline or payments will fail" \
  -P "owner=alice@example.com" \
  -P "status=investigating" \
  -P "raised_date=2024-02-01"

# Link the risk to the issue
rela link RISK-001 becameIssue ISS-001

# Create resolution task
rela create task -P title="Migrate to Payment API v3"
rela update TASK-009 \
  -P "description=Update all payment integrations to use Payment API v3" \
  -P "assignee=alice@example.com" \
  -P "estimate=5 days" \
  -P "status=ready"

rela link ISS-001 resolvedBy TASK-009
```

## Part 7: Stakeholder Management

### Define Stakeholders

A stakeholder is a person with an interest in the project. A meeting is where
decisions get made. Add both types and their relations to `schema.yaml`.

Add this at the end of the `entities:` section:

```yaml
  stakeholder:
    label: Stakeholder
    aliases: [stk]
    id_prefix: "STK-"
    id_type: sequential
    properties:
      name:
        type: string
        required: true
      role:
        type: string
      organization:
        type: string
      influence:
        type: enum
        values: [high, medium, low]
      interest:
        type: enum
        values: [high, medium, low]
      communication_preference:
        type: string
      engagement_approach:
        type: string

  meeting:
    label: Meeting
    aliases: [mtg]
    id_prefix: "MTG-"
    id_type: sequential
    properties:
      title:
        type: string
        required: true
      date:
        type: date
      attendees:
        type: string
      meeting_type:
        type: enum
        values: [standup, planning, review, retrospective, steering, workshop, ad_hoc]
```

Add this at the end of the `relations:` section:

```yaml
  ownedBy:
    label: owned by
    description: A goal or feature is owned by a stakeholder
    from: [goal, feature, epic]
    to: [stakeholder]
    max_outgoing: 1
    inverse: owns

  interestedIn:
    label: interested in
    description: A stakeholder is interested in items
    from: [stakeholder]
    to: [goal, feature, milestone]
    inverse: hasStakeholder

  consulted:
    label: consulted
    description: A stakeholder was consulted for a decision
    from: [decision]
    to: [stakeholder]
    inverse: consultedFor

  decidedIn:
    label: decided in
    description: A decision was made in a meeting
    from: [decision]
    to: [meeting]
    inverse: produced

  attended:
    label: attended
    description: A stakeholder attended a meeting
    from: [stakeholder]
    to: [meeting]
    inverse: attendedBy

  discussed:
    label: discussed
    description: A meeting discussed items
    from: [meeting]
    to: [feature, risk, issue, decision]
    inverse: discussedIn
```

Then create the stakeholders:

```bash
rela create stakeholder -P name="Sarah Johnson"
rela update STK-001 \
  -P "role=VP of Product" \
  -P "organization=Product Team" \
  -P "influence=high" \
  -P "interest=high" \
  -P "communication_preference=Weekly email summary + monthly steering" \
  -P "engagement_approach=Strategic updates; involve in major decisions"

rela create stakeholder -P name="Mike Chen"
rela update STK-002 \
  -P "role=Engineering Director" \
  -P "organization=Engineering" \
  -P "influence=high" \
  -P "interest=high" \
  -P "communication_preference=Daily standups + team chat" \
  -P "engagement_approach=Technical deep-dives; involve in architecture"

rela create stakeholder -P name="Lisa Park"
rela update STK-003 \
  -P "role=Customer Success Lead" \
  -P "organization=Customer Success" \
  -P "influence=medium" \
  -P "interest=high" \
  -P "communication_preference=Bi-weekly sync + feature demos" \
  -P "engagement_approach=Customer feedback channel; beta testing coordination"

rela create stakeholder -P name="David Kim"
rela update STK-004 \
  -P "role=CFO" \
  -P "organization=Finance" \
  -P "influence=high" \
  -P "interest=medium" \
  -P "communication_preference=Monthly business review" \
  -P "engagement_approach=ROI metrics; budget impacts only"
```

### Link Stakeholders to Items

```bash
# Ownership
rela link GOAL-001 ownedBy STK-001
rela link GOAL-003 ownedBy STK-002
rela link EPIC-001 ownedBy STK-001
rela link EPIC-003 ownedBy STK-002

# Interest
rela link STK-003 interestedIn GOAL-001
rela link STK-003 interestedIn FEAT-001
rela link STK-004 interestedIn GOAL-001
rela link STK-004 interestedIn MS-002

# Decision consultation
rela link DEC-001 consulted STK-002
rela link DEC-002 consulted STK-002
```

### Record a Meeting

Record the meeting where the team decided on GraphQL, and link the decision to it:

```bash
rela create meeting -P title="Architecture Review - Mobile API"
rela update MTG-001 \
  -P "date=2024-01-15" \
  -P "attendees=Alice\, Bob\, Charlie\, Diana" \
  -P "meeting_type=workshop"

rela link DEC-001 decidedIn MTG-001
```

### Track Meeting Attendance

```bash
rela link STK-001 attended MTG-001
rela link STK-002 attended MTG-001
```

## Part 8: Knowledge Management

### Record a Retrospective

A retrospective looks back on a sprint. An improvement is a change that comes
out of it. Add both types and their relations to `schema.yaml`.

Add this at the end of the `entities:` section:

```yaml
  retrospective:
    label: Retrospective
    aliases: [retro]
    id_prefix: "RETRO-"
    id_type: sequential
    properties:
      title:
        type: string
        required: true
      date:
        type: date
      what_went_well:
        type: string
      what_needs_improvement:
        type: string
      team:
        type: string

  improvement:
    label: Improvement
    aliases: [imp]
    id_prefix: "IMP-"
    id_type: sequential
    properties:
      title:
        type: string
        required: true
      description:
        type: string
      owner:
        type: string
      status:
        type: work_status
      expected_benefit:
        type: string
```

Add this at the end of the `relations:` section:

```yaml
  produces:
    label: produces
    description: A retrospective produces improvements
    from: [retrospective]
    to: [improvement]
    inverse: identifiedIn

  improvesProcess:
    label: improves process
    description: An improvement enhances how we work
    from: [improvement]
    to: [goal]
    inverse: improvedBy
```

Then record the retrospective:

```bash
rela create retrospective -P title="Sprint 23 Retrospective"
rela update RETRO-001 \
  -P "date=2024-02-15" \
  -P "team=Platform Team" \
  -P "what_went_well=Automated deployments saved time; good team collaboration" \
  -P "what_needs_improvement=Too many meetings; unclear priorities mid-sprint"
```

### Create Improvements from Retro

```bash
rela create improvement -P title="Implement no-meeting Wednesdays"
rela update IMP-001 \
  -P "description=Reserve Wednesdays for focused development work" \
  -P "owner=bob@example.com" \
  -P "status=in_progress" \
  -P "expected_benefit=Increase deep work time by 20%"

rela create improvement -P title="Add priority labels to sprint items"
rela update IMP-002 \
  -P "description=Clear P0/P1/P2 labels on all sprint items" \
  -P "owner=alice@example.com" \
  -P "status=done" \
  -P "expected_benefit=Reduce priority confusion"

rela link RETRO-001 produces IMP-001
rela link RETRO-001 produces IMP-002
```

### Link Improvements to Goals

```bash
rela link IMP-001 improvesProcess GOAL-002
rela link IMP-002 improvesProcess GOAL-002
```

## Part 9: Analysis and Reporting

### Check for Orphan Work

Find tasks that don't trace back to any goal:

```bash
rela analyze orphans
```

### Trace Dependencies

Trace everything related to a goal:

```bash
rela trace from GOAL-001
```

This shows the full hierarchy: Goal → Epics → Features → Tasks

Trace what's needed for a specific task:

```bash
rela trace to TASK-001
```

Find the path between any two items:

```bash
rela trace path GOAL-001 TASK-001
```

### Find Blocked Items

```bash
rela list task --filter "entity.status == 'blocked'"
rela list feature --filter "entity.status == 'blocked'"
```

### View Risk Exposure

```bash
rela list risk --filter "entity.exposure == 'high'"
rela list risk --filter "entity.status == 'occurred'"
```

### Generate Reports

Export data for reporting:

```bash
# Export everything, with relations, as JSON
rela export --all --with-relations > project-data.json

# Export the tasks as CSV for a spreadsheet
rela export task -f csv > tasks.csv

# Draw the graph (needs Graphviz)
rela graph --file dependencies.png -f png
```

## Part 10: Using the Web App

The command line is one way in. The same project also runs as a web app with
lists, boards and forms. Download the tutorial's
[data-entry.yaml](https://github.com/Sourcehaven-BV/rela/blob/develop/tutorials/project-management/project/data-entry.yaml)
into your project folder; it configures them. Start the server in the project folder
and open <http://localhost:8080>:

```bash
rela-server -project .
```

<!-- markdownlint-disable MD013 -->
```rela
create("bug", { id = "BUG-001", title = "Password reset emails marked as spam", description = "Reset emails going to spam folder for Gmail users", severity = "major", found_in = "v1.9.2", assignee = "alice@example.com", status = "in_progress" })
create("decision", { id = "DEC-001", title = "Use GraphQL for Mobile API", context = "Mobile app needs efficient data fetching with bandwidth constraints", options_considered = "1. REST API, 2. GraphQL, 3. gRPC", chosen_option = "GraphQL", rationale = "Allows mobile to request exactly needed fields, reducing bandwidth by ~40%", consequences = "Team needs GraphQL training; adds complexity to backend", decided_by = "Architecture Team", decided_date = "2024-01-15", status = "decided" })
create("decision", { id = "DEC-002", title = "Adopt Kubernetes for container orchestration", context = "Need container orchestration for microservices deployment", options_considered = "1. Docker Swarm, 2. Kubernetes, 3. ECS", chosen_option = "Kubernetes (EKS)", rationale = "Industry standard, strong ecosystem, team has experience", consequences = "Higher infrastructure cost; need to manage cluster", decided_by = "Platform Team", decided_date = "2024-01-20", status = "decided" })
create("epic", { id = "EPIC-001", title = "Self-service Account Management", description = "Enable customers to manage their accounts without support intervention", target_release = "v2.0", status = "active", priority = "high" })
create("epic", { id = "EPIC-002", title = "Mobile App Redesign", description = "Complete redesign of mobile shopping experience", target_release = "v2.1", status = "active", priority = "high" })
create("epic", { id = "EPIC-003", title = "Infrastructure Reliability", description = "Improve system reliability through better monitoring and redundancy", target_release = "v2.0", status = "active", priority = "critical" })
create("feature", { id = "FEAT-001", title = "Password Reset Flow", description = "Allow users to reset passwords via email or SMS", acceptance_criteria = "Users can reset password within 2 minutes", status = "ready", priority = "high", estimate = "5 points" })
create("feature", { id = "FEAT-002", title = "Profile Management", description = "Users can update profile info, preferences, and communication settings", status = "backlog", priority = "medium", estimate = "8 points" })
create("feature", { id = "FEAT-003", title = "Order History Dashboard", description = "View past orders with filtering and search", status = "backlog", priority = "medium", estimate = "8 points" })
create("feature", { id = "FEAT-004", title = "Mobile Checkout Redesign", description = "Streamlined mobile checkout with Apple Pay and Google Pay", status = "backlog", priority = "high", estimate = "13 points" })
create("feature", { id = "FEAT-005", title = "Automated Failover", description = "Automatic failover to backup systems on primary failure", status = "in_progress", priority = "critical", estimate = "13 points" })
create("goal", { id = "GOAL-001", title = "Increase customer retention by 15%", description = "Reduce churn and increase repeat purchases through improved user experience", success_criteria = "Customer retention rate improves from 45% to 60% YoY", target_date = "2024-12-31", status = "active", priority = "critical" })
create("goal", { id = "GOAL-002", title = "Reduce time-to-market by 30%", description = "Accelerate feature delivery through improved tooling and processes", success_criteria = "Average feature cycle time drops from 6 weeks to 4 weeks", target_date = "2024-09-30", status = "active", priority = "high" })
create("goal", { id = "GOAL-003", title = "Achieve 99.9% platform uptime", description = "Improve reliability to support business growth", success_criteria = "Monthly uptime consistently exceeds 99.9%", target_date = "2024-06-30", status = "active", priority = "high" })
create("improvement", { id = "IMP-001", title = "Implement no-meeting Wednesdays", description = "Reserve Wednesdays for focused development work", owner = "bob@example.com", status = "in_progress", expected_benefit = "Increase deep work time by 20%" })
create("improvement", { id = "IMP-002", title = "Add priority labels to sprint items", description = "Clear P0/P1/P2 labels on all sprint items", owner = "alice@example.com", status = "done", expected_benefit = "Reduce priority confusion" })
create("issue", { id = "ISS-001", title = "Payment API v2 Sunset Announced", description = "Payment provider announced v2 API end-of-life in 6 months", impact = "Must migrate before deadline or payments will fail", owner = "alice@example.com", status = "investigating", raised_date = "2024-02-01" })
create("meeting", { id = "MTG-001", title = "Architecture Review - Mobile API", date = "2024-01-15", attendees = "Alice, Bob, Charlie, Diana", meeting_type = "workshop" })
create("milestone", { id = "MS-001", title = "Phase 1: Foundation", target_date = "2024-03-31", status = "active" })
create("milestone", { id = "MS-002", title = "Phase 2: Self-Service Launch", target_date = "2024-06-30", status = "draft" })
create("milestone", { id = "MS-003", title = "Phase 3: Mobile Relaunch", target_date = "2024-09-30", status = "draft" })
create("retrospective", { id = "RETRO-001", title = "Sprint 23 Retrospective", date = "2024-02-15", what_went_well = "Automated deployments saved time; good team collaboration", what_needs_improvement = "Too many meetings; unclear priorities mid-sprint", team = "Platform Team" })
create("risk", { id = "RISK-001", title = "Third-party Payment Provider API Changes", description = "Payment provider may deprecate current API version", likelihood = "likely", impact = "major", exposure = "high", mitigation_strategy = "Abstract payment integration; monitor deprecation notices", contingency_plan = "Maintain ability to switch providers within 2 weeks", owner = "alice@example.com", status = "mitigating" })
create("risk", { id = "RISK-002", title = "Key Team Member Departure", description = "Single point of failure in infrastructure knowledge", likelihood = "possible", impact = "major", exposure = "medium", mitigation_strategy = "Document all systems; cross-train team members", owner = "bob@example.com", status = "mitigating" })
create("risk", { id = "RISK-003", title = "Mobile App Store Rejection", description = "App updates may be rejected by Apple/Google", likelihood = "possible", impact = "moderate", exposure = "medium", mitigation_strategy = "Follow guidelines strictly; pre-submit review", owner = "bob@example.com", status = "identified" })
create("stakeholder", { id = "STK-001", role = "VP of Product", organization = "Product Team", influence = "high", interest = "high", communication_preference = "Weekly email summary + monthly steering", engagement_approach = "Strategic updates; involve in major decisions", name = "Sarah Johnson" })
create("stakeholder", { id = "STK-002", role = "Engineering Director", organization = "Engineering", influence = "high", interest = "high", communication_preference = "Daily standups + team chat", engagement_approach = "Technical deep-dives; involve in architecture", name = "Mike Chen" })
create("stakeholder", { id = "STK-003", role = "Customer Success Lead", organization = "Customer Success", influence = "medium", interest = "high", communication_preference = "Bi-weekly sync + feature demos", engagement_approach = "Customer feedback channel; beta testing coordination", name = "Lisa Park" })
create("stakeholder", { id = "STK-004", role = "CFO", organization = "Finance", influence = "high", interest = "medium", communication_preference = "Monthly business review", engagement_approach = "ROI metrics; budget impacts only", name = "David Kim" })
create("task", { id = "TASK-001", title = "Implement email verification service", description = "Build service to send and verify email tokens", assignee = "alice@example.com", status = "in_progress", estimate = "2 days" })
create("task", { id = "TASK-002", title = "Create password reset UI", description = "Frontend forms for password reset flow", assignee = "bob@example.com", status = "ready", estimate = "3 days" })
create("task", { id = "TASK-003", title = "Add SMS verification option", description = "Integrate Twilio for SMS-based verification", assignee = "alice@example.com", status = "backlog", estimate = "2 days" })
create("task", { id = "TASK-004", title = "Set up health check endpoints", description = "Add /health endpoints to all services", assignee = "charlie@example.com", status = "done", estimate = "1 day" })
create("task", { id = "TASK-005", title = "Configure load balancer failover", description = "Set up automatic failover in AWS ALB", assignee = "charlie@example.com", status = "in_progress", estimate = "2 days" })
create("task", { id = "TASK-006", title = "Implement database replication", description = "Set up PostgreSQL streaming replication", assignee = "charlie@example.com", status = "ready", estimate = "3 days" })
create("task", { id = "TASK-007", title = "Fix email deliverability issues", description = "Configure SPF, DKIM, and DMARC records", assignee = "alice@example.com", status = "in_progress", estimate = "1 day" })
create("task", { id = "TASK-008", title = "Create payment provider abstraction layer", description = "Build adapter pattern for payment integrations", assignee = "alice@example.com", status = "ready", estimate = "3 days" })
create("task", { id = "TASK-009", title = "Migrate to Payment API v3", description = "Update all payment integrations to use Payment API v3", assignee = "alice@example.com", status = "ready", estimate = "5 days" })
link("DEC-001", "affects", "EPIC-002")
link("DEC-001", "affects", "FEAT-004")
link("DEC-001", "consulted", "STK-002")
link("DEC-001", "decidedIn", "MTG-001")
link("DEC-002", "affects", "EPIC-003")
link("DEC-002", "affects", "FEAT-005")
link("DEC-002", "consulted", "STK-002")
link("EPIC-001", "contributesTo", "GOAL-001")
link("EPIC-002", "contributesTo", "GOAL-001")
link("EPIC-003", "contributesTo", "GOAL-003")
link("EPIC-001", "ownedBy", "STK-001")
link("EPIC-003", "ownedBy", "STK-002")
link("FEAT-001", "implementedBy", "TASK-001")
link("FEAT-001", "implementedBy", "TASK-002")
link("FEAT-001", "implementedBy", "TASK-003")
link("FEAT-001", "partOfEpic", "EPIC-001")
link("FEAT-001", "targetedFor", "MS-002")
link("FEAT-002", "partOfEpic", "EPIC-001")
link("FEAT-002", "targetedFor", "MS-002")
link("FEAT-003", "partOfEpic", "EPIC-001")
link("FEAT-003", "targetedFor", "MS-002")
link("FEAT-004", "partOfEpic", "EPIC-002")
link("FEAT-004", "targetedFor", "MS-003")
link("FEAT-005", "implementedBy", "TASK-004")
link("FEAT-005", "implementedBy", "TASK-005")
link("FEAT-005", "implementedBy", "TASK-006")
link("FEAT-005", "partOfEpic", "EPIC-003")
link("FEAT-005", "targetedFor", "MS-001")
link("GOAL-001", "ownedBy", "STK-001")
link("GOAL-003", "ownedBy", "STK-002")
link("IMP-001", "improvesProcess", "GOAL-002")
link("IMP-002", "improvesProcess", "GOAL-002")
link("ISS-001", "resolvedBy", "TASK-009")
link("RETRO-001", "produces", "IMP-001")
link("RETRO-001", "produces", "IMP-002")
link("RISK-001", "becameIssue", "ISS-001")
link("RISK-001", "mitigatedBy", "TASK-008")
link("RISK-001", "threatens", "FEAT-004")
link("RISK-001", "threatens", "MS-003")
link("RISK-002", "threatens", "FEAT-005")
link("RISK-002", "threatens", "GOAL-003")
link("RISK-003", "threatens", "EPIC-002")
link("RISK-003", "threatens", "MS-003")
link("STK-001", "attended", "MTG-001")
link("STK-002", "attended", "MTG-001")
link("STK-003", "interestedIn", "FEAT-001")
link("STK-003", "interestedIn", "GOAL-001")
link("STK-004", "interestedIn", "GOAL-001")
link("STK-004", "interestedIn", "MS-002")
link("TASK-002", "dependsOn", "TASK-001")
link("TASK-003", "dependsOn", "TASK-001")
link("TASK-005", "dependsOn", "TASK-004")
link("TASK-006", "dependsOn", "TASK-005")
link("TASK-007", "fixes", "BUG-001")
```
<!-- markdownlint-enable MD013 -->

The screenshots below show the project as it stands after Part 9:
`rela count{ type = "goal" }` goals, `rela count{ type = "feature" }`
features, `rela count{ type = "task" }` tasks and
`rela count{ type = "risk" }` risks.

### The task board

The board groups tasks by status. Drag a card to change its status:

```rela
screenshot{ view = "kanban", list = "task_board", as = "team",
  out = "pm-task-board.png", alt = "The task board with a column per status" }
```

### The risk register

```rela
screenshot{ view = "list", list = "risks", as = "team",
  out = "pm-risks.png", alt = "The risk register list" }
```

Open a risk to edit it. Likelihood, impact and status are choices from the
enums in the schema, and the links to what the risk threatens are edited on
the same form:

```rela
screenshot{ view = "form", type = "risk", entity = "RISK-001", form = "edit_risk", as = "team",
  arrows = {
    { at = "exposure", text = "from the schema enum", side = "right" },
  },
  out = "pm-risk-form.png", alt = "The edit form of one risk" }
```

### How a goal connects to the work

Everything that leads to the first goal, drawn from the data:

```rela
graph{ from = "GOAL-001", depth = 3, direction = "in" }
```

### Who may change what

The project's `acl.yaml` gives the team full access and stakeholders read
access:

```rela
roles_matrix{ type = "risk" }
permits{ who = "alice@example.com", op = "update", type = "risk", emit = false }
refuses{ who = "sponsor@example.com", op = "update", type = "risk", emit = false }
```

## Best Practices

### 1. Start with Goals

Always create goals first, then decompose into epics, features, and tasks.
This ensures all work traces to business value.

### 2. Link Everything

Create relationships as you create entities. An unlinked entity is an orphan
waiting to happen.

### 3. Update Status Regularly

Keep status fields current. Stale data undermines trust in the system.

### 4. Document Decisions

Every significant choice should be a decision record with context and
rationale. Future you will thank present you.

### 5. Use Analysis Before Meetings

Before steering committees or planning sessions:

```bash
rela analyze orphans
rela list risk --filter "entity.exposure == 'high'"
rela trace from GOAL-001
```

### 7. Export for Stakeholders

Non-technical stakeholders may prefer spreadsheets:

```bash
rela export risk -f csv > weekly-risks.csv
```

## Common Queries

**What's blocking the milestone?**

```bash
rela trace to MS-002
rela list feature --filter "entity.status == 'blocked'"
```

**Who cares about this feature?**

```bash
rela show FEAT-001
# Look at "has stakeholder" relationships
```

**What decisions affect this epic?**

```bash
rela show EPIC-002
# Look at "affected by" relationships
```

**What risks threaten our timeline?**

```bash
rela list risk --filter "entity.status ~= 'resolved'"
```

**What came out of the last retro?**

```bash
rela show RETRO-001
rela list improvement --filter "entity.status ~= 'done'"
```

## Next Steps

You now have a fully functional project management system. Consider:

1. **Customize the schema** for your specific needs
2. **Integrate with CI/CD** to auto-update task status
3. **Set up regular analysis** as part of your workflow
4. **Export data** to dashboards or reporting tools

For more information, see:

- [Schema Reference](../schema.md)
- [CLI Reference](../cli-reference.md)
- [Concepts: checking the data](../concepts.md#checking-the-data)
