# Spec NNNN — <slice title> (day N)

<!-- Copy to docs/specs/NNNN-<slug>.md. Shape follows spec 0002. Delete these comments. -->

- **Status:** Draft | Approved (owner, YYYY-MM-DD)
- **Slice:** day N, <where it sits in the plan>
- **Related:** <ADRs, decisions-log rows, GitHub issues, earlier specs>

## Goal

<One paragraph: what this slice delivers and why now.>

## Behaviour

<!--
Numbered items, grouped under lettered headings when there are many. Each item is one
checkable behaviour, in observable terms: what a user, client, test or CI sees.

Every numbered item that is code maps to at least one test. test-writer names its tests
after the item numbers, so each test traces back to an item. Items that are not code
(owner settings, docs, dry runs) say how they are checked instead.

Mark items that change owner-only files or settings with **(owner)**: an agent drafts the
exact change in the PR description, and the owner applies it by hand.
-->

### A. <group>

1. <behaviour>
2. <behaviour>

## Out of scope

- <what this slice deliberately leaves out, and where it is tracked instead>

## Acceptance

- Every item holds. Items <n, m> are covered by tests or by CI.
- <owner items done and recorded in the PR's owner checklist>
- `bin/check` passes on the owner's machine, and CI is green on the pull request.

## Open questions

1. <question, with the options considered>

<!-- When the owner answers, move each answer to a "Decisions (owner, YYYY-MM-DD)"
section and fold it into the items above. -->
