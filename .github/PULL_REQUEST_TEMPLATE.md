## Summary

<!-- What does this change and why? Link the issue, for example "Fixes #123". -->

## Checklist

- [ ] Tests were written first. Expected values come from the behavior of FastAPI, Starlette,
      uvicorn, or Pydantic (their source and tests).
- [ ] `make verify` passes.
- [ ] The behavior matches FastAPI, or the difference is described under "Compatibility notes".
- [ ] Public API changes (or N/A): the name is in `tools/facadegen/api.txt`, `make generate` and
      `make docs-ref` were run, and the godoc names the FastAPI equivalent.
- [ ] Documentation and examples are updated (or N/A).
- [ ] `CHANGELOG.md` has an entry under "Unreleased" for user-visible changes (or N/A).
- [ ] No new dependency in the core packages (or it was agreed in an issue).
- [ ] No code was copied from the reference implementations or from other projects.
- [ ] If AI tools helped, I reviewed every change and can explain it.
- [ ] `PLAN.md` and `docs/plan/` are not changed.

## Compatibility notes

<!-- Differences from FastAPI, if any. A maintainer records them in docs/compat.md. -->

## Decisions

<!-- Design choices a maintainer should record: public API, compatibility, dependencies, defaults. -->
