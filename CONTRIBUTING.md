# Contributing to FastAPI Go

Thank you for helping. The full contributor guide is on the documentation site:
<https://shibuiwilliam.github.io/fastapi-go/contributing/> (source: `site/docs/en/contributing/`).

## Quick summary

- Discuss first. Open an issue before you start a new feature, a public API change, a new
  dependency, or a change that makes FastAPI Go behave differently from FastAPI. Small bug fixes,
  tests, and documentation fixes can go straight to a pull request.
- Write tests first. Take the expected values from the behavior of FastAPI, Starlette, uvicorn,
  and Pydantic (their source and tests), not from memory. `make ref` fetches the pinned versions
  into `.ref/`.
- Run `make verify` before you open a pull request.
- Use Conventional Commits, for example `fix(uvicorn): ...`.
- Fill in the pull request template.
- Do not edit `PLAN.md` or `docs/plan/`. Maintainers record tasks and decisions. Describe a design
  choice or a difference from FastAPI in the pull request, and a maintainer records it.
- AI tools are welcome, but you are responsible for every change you submit.

## Reporting security issues

Do not open a public issue. See [SECURITY.md](SECURITY.md).

## Code of conduct

This project follows the Code of Conduct in [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).

## License

Contributions are licensed under the Apache License 2.0 (see [LICENSE](LICENSE)). When you submit
a contribution, Section 5 of the license applies: it is provided under the same terms, with no
additional terms. The project asks for no contributor license agreement and no sign-off.
