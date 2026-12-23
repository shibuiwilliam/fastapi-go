# Get Current User

In the previous page, the handler received the token as a string. That is not very useful yet. This page adds a dependency that turns the token into a user, so that your routes can ask for the current user directly.

## Create a user model { #create-a-user-model }

A user is a struct. The optional members are pointers, so they are `null` in the JSON when they are not set:

{* examples/security-get-current-user/main.go region[user] *}

## Create a `getCurrentUser` dependency { #create-a-getcurrentuser-dependency }

The dependency asks for the token, in the same way as the handler of the previous page, and returns a user. The result gets its own type, `CurrentUser`, because a dependency is identified by its type, and a plain `User` would stand for any user in the app.

For now, the code that turns the token into a user is a stand-in: it appends `fakedecoded` to the token. The next pages replace it with a real one:

{* examples/security-get-current-user/main.go region[current-user,get-current-user] *}

## Inject the current user { #inject-the-current-user }

A route asks for the user with a `depends:""` field of the type `CurrentUser`. The route does not need to know about the token:

{* examples/security-get-current-user/main.go region[read-users-me] *}

Register the scheme and the dependency, and then the route:

{* examples/security-get-current-user/main.go region[app] hl[3,4,5] *}

The route has no code that is specific to security, and it still needs a valid `Authorization` header, because its dependency chain reaches the scheme. The interactive docs show the route as protected for the same reason.

## Try it { #try-it }

Run the example from the root of the repository:

```sh
go run ./examples/security-get-current-user
```

Without a token, the scheme answers `401`:

{* compat/testdata/golden/security-get-current-user/002/responses.json case[no-auth] headers[content-type,www-authenticate] *}

With a token, the dependency runs, and the route returns the user that it built from the token:

{* compat/testdata/golden/security-get-current-user/002/responses.json case[bearer] *}

/// danger | This is not real security yet
The stand-in turns any token into a user. Anyone who sends a token is "the user". The example shows only how the pieces fit together. The next pages check the token for real.

As on the previous page, `Authorization: Bearer` with no token reaches the dependency with an empty token. Here it builds a user named `fakedecoded`. A real dependency must reject an empty token.
///

## Other models and reuse { #other-models-and-reuse }

You can now ask for the current user in any route, and in other dependencies. Each of them states only the type it needs, and the framework builds the token check and the user lookup once for the request.

The user can be any type. The only rule is that the type that the dependency returns is the type that the routes ask for.

## Recap { #recap }

- The dependency `getCurrentUser` asks for the token and returns the user.
- Give the user a named type, such as `CurrentUser`, so that the dependency is identified by it.
- A route that asks for `CurrentUser` is protected without any security code of its own.

The next page adds the route that creates the token, and the checks for it.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A named type for the user.** FastAPI identifies `get_current_user` by the function. FastAPI Go identifies the dependency by the type, so the result is `CurrentUser`, a type of its own.
* **Both dependencies are registered.** The scheme goes in with `fastapi.ProvideSecurity` and the function with `fastapi.Provide`. The route lists neither.
* **Optional fields are pointers.** `email: str | None = None` is a `*string`, which is `null` in the JSON when unset.

See also: [Intentional differences](../../compatibility/differences.md).
