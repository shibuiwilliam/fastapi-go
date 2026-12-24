# Testing the Lifespan

When your app has a [lifespan](lifespan.md), the tests must run it, or the code that loads your resources never runs. This page shows how `fastapitest` runs the lifespan of an app for you, how to turn it off, and what happens when several clients use one app.

## The test client runs the lifespan { #the-test-client-runs-the-lifespan }

`fastapitest.New(t, app)` runs the startup of the app when it creates the client. It runs the shutdown when the client is closed, which `t.Cleanup` does at the end of the test. You do not call `Startup` and `Shutdown` yourself.

The app of this page fills a store of items at startup and clears it at shutdown:

{* examples/testing-events/main.go region[items] *}

{* examples/testing-events/main.go region[app] hl[3,5] *}

The route reads one item, and answers `404` when it is not there:

{* examples/testing-events/main.go region[read-items] *}

The test checks each stage. Before the client exists, the store is empty. After `fastapitest.New`, the lifespan has started and the store has two items. After the requests, the items are still there. When the test closes the client, the shutdown function has cleared them:

{* examples/testing-events/main_test.go region[test-read-items] hl[8,10,13,20,21] *}

The call `c.Close()` simulates the end of the app. You do not have to call it, because `t.Cleanup` does. Call it when the test needs to check what the shutdown did, as this test does.

/// info
In Starlette, the lifespan runs only when the `TestClient` is used as a context manager (`with TestClient(app) as client`). `fastapitest.New` always runs it, because it has `t.Cleanup` to clean up, and a test that forgets the shutdown cannot leak a resource.
///

## Without the lifespan { #without-the-lifespan }

To run a test without the lifespan, pass `fastapitest.NoLifespan()`. The app then has no items, so asking for one is a `404` here:

{* examples/testing-events/main_test.go region[test-without] hl[3] *}

This is useful for a test that does not need the resources, or when you want to start and stop the app yourself with `app.Startup(ctx)` and `app.Shutdown(ctx)`. `fastapitest.WithLifespan()` is the default, and only states the intention.

## Several clients, one app { #several-clients-one-app }

An app can start only once, so `Startup` cannot be called twice in a row. Two clients that use the same app share one lifespan. The first `New` starts it, and the last `Close` stops it:

{* examples/testing-events/main_test.go region[test-shared] hl[5,6,7,8,11,12] *}

The lifespan is still running after the first client closes, because the second is open. It ends only when the second one closes.

## Lifespan dependencies in tests { #lifespan-dependencies-in-tests }

A dependency with the `lifespan` scope is created by `Startup`, with the overrides that exist at that moment. If a test needs a different value, call `fastapi.Override` before `fastapitest.New`. A change after `Startup` makes the requests that use the dependency fail with a `500`. See [Testing dependencies](testing-dependencies.md).

## Recap { #recap }

- `fastapitest.New` runs `Startup`, and the client's `Close`, called by `t.Cleanup`, runs `Shutdown`.
- Use `fastapitest.NoLifespan()` to turn it off.
- Several clients of one app share one lifespan, from the first `New` to the last `Close`.
- Set overrides for lifespan dependencies before you create the client.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **The lifespan runs by default.** FastAPI's `TestClient` runs it only inside `with TestClient(app) as client`. `fastapitest.New` always runs it, and `NoLifespan()` opts out.
* **`Close` ends the block.** The end of the `with` block is `c.Close()`, or the end of the test.
* **Clients share the lifespan.** Starlette's context manager starts the app again for each `with`. `fastapitest` starts the app once for all the clients of that app, because `Startup` cannot be called twice in a row.
* **Failures use `t`.** The client reports problems through `t`, for example a failed `Build`, so there is no error value to check.

See also: [Intentional differences](../compatibility/differences.md).
