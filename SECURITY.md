# Security Policy

## Supported versions

FastAPI Go is in the v0.x series. Security fixes are made on `main` and released in a patch
release of the latest minor version.

| Version | Supported |
|---|---|
| Latest minor release (v0.Y.x) | Yes |
| Older minor releases | No |

## Reporting a vulnerability

Do not report security vulnerabilities in public issues, pull requests, or discussions.

Report them privately with GitHub's private vulnerability reporting: open the **Security** tab of
this repository and select **Report a vulnerability**
(<https://github.com/shibuiwilliam/fastapi-go/security/advisories/new>).

Please include:

- the affected package and version or commit,
- a minimal way to reproduce the problem,
- the impact you expect, and
- a suggested fix, if you have one.

## What happens next

- We aim to acknowledge the report within 7 days. This is a best-effort goal, not a guarantee.
- We discuss the report in the private advisory, and may invite you to a temporary private fork
  to work on the fix.
- We publish the fix in a patch release together with the advisory. GitHub can assign a CVE.
- We credit you in the advisory unless you ask us not to.

## Scope

In scope: the Go module `github.com/shibuiwilliam/fastapi-go` (the root package, its
subpackages, the `uvicorn` server, and the `fastapi-go` command) and the module
`github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet`.

Out of scope:

- vulnerabilities in FastAPI, Starlette, uvicorn, or Pydantic: report them to those projects;
- vulnerabilities in third-party Go modules: report them upstream, and tell us if FastAPI Go is
  affected;
- code under `examples/` and `compat/`, which is not meant for production (open a normal issue if
  an example teaches an unsafe practice).
