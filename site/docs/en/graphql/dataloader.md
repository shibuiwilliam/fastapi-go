# DataLoader

A GraphQL query can ask for a list and, for every item of the list, a field that needs a database call. Done naively, a list of 100 books makes 1 call for the books and 100 calls for their authors, the "N+1" problem. A `graphql.Loader` collects the keys that the resolvers ask for, makes one call for all of them, and gives each resolver its value.

## The problem { #the-problem }

This query asks for the author of every book:

```graphql
{ books { title author { name } } }
```

The `author` field is a resolver, so it runs once for each book. If each run called the database, four books would make four calls, and two of the four books have the same author.

## Make a loader { #make-a-loader }

`graphql.NewLoader` takes a `fetch` function. It receives all the keys that were asked for in a batch, and it returns the values in the same order, with the errors:

{* examples/graphql/full.go region[full-loader] hl[5,6,17] *}

- `fetch` returns a slice of values with one value for each key, in the same order, and a slice of errors. The errors can be `nil` (no key failed), a slice with one error (every key failed with it), or a slice with one entry for each key (`nil` for a key that was found).
- A key that `fetch` cannot find should get an error of its own, such as a `*graphql.Error` with the code `NOT_FOUND`, so that only the fields that asked for it fail. The example gives each missing author an error of its own.
- If the lengths do not fit, every key fails with an error (`graphql: loader fetch returned 3 values for 5 keys`). If `fetch` panics, the panic is recovered, and every key of the batch fails.

The example counts the calls of `fetch` in `authorFetches`, and the test of the example checks that the authors of the four books come in one call.

## Provide it once for each operation { #provide-it-once-for-each-operation }

A loader keeps a cache, and its batches belong to the operation that uses it. So you make a new loader for each operation, in a provider. That is the provider you saw in the example, and the cache of the dependency system gives every resolver of the operation the same loader:

{* examples/graphql/full.go region[full-loader-type] *}

The type of a dependency is what the framework uses to find its provider. `authorLoader` is an alias, so it is the same type as `graphql.Loader[int, *Author]`. If you need two loaders with the same key and value types, give each one its own named type (`type Email string`) or put the loaders in a struct. The [unified example](with-rest.md#one-set-of-handlers-three-protocols) does the second:

{* examples/unified/main.go region[loader] *}

/// warning | Do not create a loader for the whole App
A loader that you make once and share (with `fastapi.ProvideValue`, or in a lifespan) works, but its cache then lives longer than any operation. It can hold data that is stale, or that belongs to another user. Operations that share a loader also share the loads that are in flight, and one that waits for a key that another operation started gets that operation's cancellation error when the first ends early. Make the loader in a provider, for each operation.
///

## Use it in a resolver { #use-it-in-a-resolver }

A resolver asks for the loader with `depends:""` and calls `Load` with its own context:

{* examples/graphql/full.go region[full-author-field] hl[3,5] *}

Pass the context that the resolver got, or a context made from it. That is how the loader knows which operation the call belongs to. A `Load` with a context that has nothing to do with the operation (a new goroutine with `context.Background()`) is batched by the time window only.

The `Loader` has these methods:

| Method | Use |
|---|---|
| `Load(ctx, key)` | Get the value of one key. It waits for the batch. |
| `LoadMany(ctx, keys)` | Get several values, and an error for each key. |
| `Prime(key, value)` | Put a value in the cache, for example from a list that you already have. |
| `Clear(key)` | Forget a key, so that the next `Load` fetches it again. |

Ask the bookshop for two books, with their authors:

```graphql
{ books(first: 2) { title author { name } } }
```

```json
{
  "data": {
    "books": [
      {"title": "The Dispossessed", "author": {"name": "Ursula K. Le Guin"}},
      {"title": "Solaris", "author": {"name": "Stanislaw Lem"}}
    ]
  }
}
```

## When the batch is sent { #when-the-batch-is-sent }

The batch is sent when every resolver of the operation is waiting, either for a loader or for its children. At that moment all the resolvers of one level of the result have called `Load`, so the batch holds all their keys. You do not tune a time window for this.

A time window is a safety net for the cases in which the resolvers do not all stop, for example when one of them waits for another service. It is 1 millisecond by default. In REST handlers, or any code that is not a resolver, the batch is sent by the window and by the size limit only.

The options of `graphql.NewLoader` are:

| Option | Default | Meaning |
|---|---|---|
| `graphql.LoaderMaxBatch(n)` | no limit | Send the batch as soon as it has `n` keys. |
| `graphql.LoaderWait(d)` | 1 ms | The longest time to wait for more keys. |
| `graphql.LoaderCache(false)` | cache on | Do not remember results. |

The cache remembers the results of a key, successes and errors, for the life of the loader. Two `Load` calls for the same key in one batch use one key in the call to `fetch`. Because the cache also keeps a failure of a whole batch, call `Clear` when you want to try a key again.

A resolver that starts goroutines of its own can call `Load` from them with the resolver's context. The batch can then be sent a little early and be smaller, and the results are still right.

/// info | Technical details
`fetch` runs on a goroutine of the operation, with the context of the first resolver that added a key to the batch, so it ends when that operation ends. It may call another loader. The goroutines of the operation, including the ones that send batches, have all ended when the operation returns.
///

## Lists and goroutines { #lists-and-goroutines }

For a list whose items have a resolver, the executor starts a task for each item before it waits for any of them, so that the loader sees all the keys. A list of a million items is a million tasks. Bound the size of a list with an argument such as `first`, and tell the complexity limit about it with `graphql.ListSizeArg`. See [Query Limits and Production Settings](limits.md).
