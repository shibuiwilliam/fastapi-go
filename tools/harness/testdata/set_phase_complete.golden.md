# PLAN.md — Fixture plan

- Last updated: 2026-12-21 (PH-01, PH-02 done)

---

## 0. Progress summary

| Phase | Name | Milestone | Done / Total | Status |
|---|---|---|---|---|
| P0 | Foundation | M0 | 1 / 3 | In progress |
| PH | Harness | M0 | 2 / 2 | Done |
| P1 | Library | M1 | 0 / 3 | Not started |
| **Total** | | | **3 / 8** | |

### Current focus
- Example

---

## 1. Milestones

| ID | Name | Exit Criteria |
|---|---|---|
| M0 | Foundation ready | The foundation is in place |
| M1 | Hello | It runs |

---

## 2. Task list

### P0 Foundation (M0)

- [x] **P0-01** Skeleton — deps: none — agent: `impl` (2026-12-19 done. Has a note (with parentheses))
  - Content:
    - Create the skeleton.
  - DoD: The build passes.
- [ ] **P0-02** Makefile — deps: P0-01 — agent: `impl`
  - Content: Create the targets.
  - DoD: It works.
- [ ] **P0-03** Design — deps: P0-01, PH-01 — agent: `design` (parallel OK)
  - Content: Design it.
  - DoD: The document exists.

### PH Harness (M0)

- [x] **PH-01** Agents — deps: none — agent: `main` (2026-12-21 done)
  - Content: Build them.
  - DoD: It works.
- [x] **PH-02** CLI — deps: P0-01 — agent: `impl→docs` (2026-12-21 done)
  - Content: Build it.
  - DoD: The tests pass.

### P1 Library (M1)

- [ ] **P1-01** Types — deps: P0-02 — agent: `impl`
  - Content: Build the types.
  - DoD: It passes.
- [ ] **P1-02** Types part 2 — deps: P1-01 — agent: `impl`
  - Content: The rest.
  - DoD: It passes.
- [ ] **P1-03** Integration tests — deps: P1-01~P1-02, M0 — agent: `test`
  - Content: Tests.
  - DoD: It passes.

---

## 3. Decision log

| ID | Date | Decision | Rationale / notes |
|---|---|---|---|
| D-001 | 2026-12-19 | Decided something | Reason |
| D-002 | 2026-12-20 | Another thing<br>second line | Reason 2 |

---

## 4. Open Questions / Risks

### Open Questions
| ID | Question | When to decide | Current policy |
|---|---|---|---|
| Q-01 | Something | P1 | Policy |

### Risks
| ID | Risk | Impact | Mitigation |
|---|---|---|---|
| R-01 | Something | High | Mitigation |
