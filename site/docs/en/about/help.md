# Help FastAPI Go

This page says where to ask a question, report a bug, or report a security problem, and what to include so that someone can help you quickly. You can also help other people, and the project itself.

## Before you ask { #before-you-ask }

Most questions are answered by a page that already exists. Check these first:

- The [tutorial](../tutorial/index.md) and the [advanced guide](../advanced/index.md) show how each feature works, with code that is tested.
- The [reference](../reference/index.md) lists the names, the options, and the struct tags.
- [Compatibility](../compatibility/index.md) tells you whether FastAPI Go behaves like FastAPI for a feature, and [Common Pitfalls](../migration/pitfalls.md) lists the differences that surprise people.
- The [FAQ](faq.md) answers the common questions.
- The [release notes](../release-notes.md) list what changed in each version.

The package documentation at [pkg.go.dev](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go) describes every public name.

## Ask a question { #ask-a-question }

Ask how to use FastAPI Go in the Q&A category of [GitHub Discussions](https://github.com/shibuiwilliam/fastapi-go/discussions/categories/q-a). A question there helps the next person who has the same problem. Search the discussions first, because the answer may exist.

A good question has:

- what you want to do, and what you tried,
- the smallest code that shows the problem,
- the version of FastAPI Go and the version of Go, and
- what you expected, and what you got instead.

Do not paste secrets, such as tokens, passwords, or keys, into a question.

## Report a bug { #report-a-bug }

Open an issue on [GitHub Issues](https://github.com/shibuiwilliam/fastapi-go/issues/new/choose) and choose the form that fits:

- **Bug report** is for something that does not work as the documentation says. The form asks for the version, the Go version, your operating system, a minimal program that reproduces the problem, the request, and the expected and the actual result.
- **Difference from FastAPI** is for a request that FastAPI Go answers differently from FastAPI. Show the FastAPI app, the FastAPI Go app, the request, and the two responses. First read [Intentional Differences](../compatibility/differences.md), because the behavior may be a known and deliberate difference.
- **Documentation** is for a mistake or a gap in a page. Give the page address and say what is wrong.
- **Feature request** is for a new feature or a change in the public API. Say which problem you want to solve and, if there is one, which feature of FastAPI it matches.

Search the existing issues before you open a new one.

## Report a security problem { #report-a-security-problem }

Do not report a vulnerability in a public issue, a pull request, or a discussion. Use GitHub's private vulnerability reporting instead. Open the **Security** tab of the repository, and choose **Report a vulnerability**, or go to [the advisory form](https://github.com/shibuiwilliam/fastapi-go/security/advisories/new). The [security policy](https://github.com/shibuiwilliam/fastapi-go/blob/main/SECURITY.md) lists what is in scope and what happens after you report.

## Help the project { #help-the-project }

You can help in several ways:

- Answer a question in the discussions.
- Report a difference from FastAPI that you find, with a request that shows it. These reports make the compatibility better for everyone.
- Fix a mistake in the documentation, or [translate it](../contributing/translations.md).
- Send a bug fix or a feature. The [contributing guide](../contributing/index.md) explains how to set up the repository, how the tests are written, and how a change is reviewed. Open an issue before you start a larger change.

Everyone who takes part follows the [code of conduct](https://github.com/shibuiwilliam/fastapi-go/blob/main/CODE_OF_CONDUCT.md).
