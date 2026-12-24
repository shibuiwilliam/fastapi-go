// Command unified serves one set of handlers over three protocols: REST, gRPC and GraphQL
// (docs/design/grpc.md 9.13, docs/design/api.md 1.5). FastAPI has no counterpart; it is the
// reason to build the three on one engine.
//
//	go run ./examples/unified --port 8000
//
// The handlers are ordinary FastAPI-style functions, func(ctx, In) (Out, error), and the
// App registers each of them three times: as a route, as a gRPC method and as a GraphQL
// field. The input and output structs, the dependencies (the database session with its
// cleanup, the current user), the constraint tags and the errors are shared. One port
// answers all of them:
//
//	curl -H 'Authorization: Bearer alice-token' localhost:8000/items/1
//
//	curl -X POST localhost:8000/graphql -H 'Authorization: Bearer alice-token' \
//	     -H 'Content-Type: application/json' -d '{"query": "{ item(itemId: 1) { name } }"}'
//
//	grpcurl -plaintext -H 'authorization: Bearer alice-token' -d '{"item_id": 1}' \
//	     localhost:8000 items.v1.ItemService/GetItem
//
//docs:start imports
package main

import (
	"context"
	"iter"
	"slices"
	"sync"
	"sync/atomic"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/security"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:end imports

// Item is the response of the handlers. One struct is three things at once: the JSON of
// the REST answer (the json tags), the protobuf message of gRPC (the pb tags give the
// field numbers, which gRPC needs to be explicit about) and the object type of GraphQL
// (the field names, camel-cased: supplierId). The constraint tags validate the response in
// every protocol.
//
//docs:start models
type Item struct {
	ID         int      `json:"id" pb:"1"`
	Name       string   `json:"name" pb:"2"`
	Price      float64  `json:"price" pb:"3" gt:"0"`
	Tags       []string `json:"tags" pb:"4"`
	SupplierID int      `json:"supplier_id" pb:"5"`
	// Cost is for REST and GraphQL only: pb:"-" keeps it out of the gRPC message.
	Cost float64 `json:"cost" pb:"-"`
}

// NewItem is a request body in REST, the request message in gRPC and an input object in
// GraphQL. The constraint tags are checked by the same validator in all three.
type NewItem struct {
	Name       string   `json:"name" pb:"1" min_length:"1" max_length:"50"`
	Price      float64  `json:"price" pb:"2" gt:"0"`
	Tags       []string `json:"tags" pb:"3"`
	SupplierID int      `json:"supplier_id" pb:"4" ge:"1"`
}

// ItemPage is a page of a list.
type ItemPage struct {
	Items []*Item `json:"items" pb:"1"`
	Total int     `json:"total" pb:"2"`
}

// Supplier is reachable in GraphQL only (a field of Item, resolved with a DataLoader).
type Supplier struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

//docs:end models

// User is who the Authorization header names.
type User struct {
	Name     string
	CanWrite bool
}

// CurrentUser is the dependency that the handlers ask for. A named type of its own,
// because dependencies are keyed by type.
type CurrentUser User

// Token is the credential of the OAuth2PasswordBearer scheme.
type Token string

var users = map[Token]User{
	"alice-token": {Name: "alice", CanWrite: true},
	"bob-token":   {Name: "bob"},
}

// Store is an in-memory stand-in for a database, with counters that the tests read.
type Store struct {
	mu        sync.Mutex
	items     []*Item
	suppliers map[int]*Supplier

	opened, closed, supplierFetches atomic.Int64
}

// NewStore returns a store with two items and two suppliers.
func NewStore() *Store {
	return &Store{
		items: []*Item{
			{ID: 1, Name: "Plumbus", Price: 9.99, Tags: []string{"home"}, SupplierID: 1, Cost: 5},
			{ID: 2, Name: "Portal Gun", Price: 42, Tags: []string{"lab", "travel"}, SupplierID: 2, Cost: 30},
		},
		suppliers: map[int]*Supplier{1: {ID: 1, Name: "Acme"}, 2: {ID: 2, Name: "Globex"}},
	}
}

// Has reports whether an item with the name is stored.
func (s *Store) Has(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.items, func(it *Item) bool { return it.Name == name })
}

// Sessions is the number of database sessions that are open now; Opened is how many were
// opened in all.
func (s *Store) Sessions() int64 { return s.opened.Load() - s.closed.Load() }

// Opened is how many sessions were opened in all.
func (s *Store) Opened() int64 { return s.opened.Load() }

// SupplierFetches is the number of queries that asked for suppliers.
func (s *Store) SupplierFetches() int64 { return s.supplierFetches.Load() }

// DB is a session on the store. The provider opens one for each request and its cleanup
// closes it, in REST, in gRPC and in GraphQL alike.
type DB struct{ store *Store }

func (db *DB) get(id int) (*Item, bool) {
	db.store.mu.Lock()
	defer db.store.mu.Unlock()
	for _, it := range db.store.items {
		if it.ID == id {
			c := *it
			return &c, true
		}
	}
	return nil, false
}

func (db *DB) list(limit int) ([]*Item, int) {
	db.store.mu.Lock()
	defer db.store.mu.Unlock()
	n := min(limit, len(db.store.items))
	out := make([]*Item, n)
	for i := range n {
		c := *db.store.items[i]
		out[i] = &c
	}
	return out, len(db.store.items)
}

func (db *DB) create(in NewItem) (*Item, bool) {
	db.store.mu.Lock()
	defer db.store.mu.Unlock()
	if slices.ContainsFunc(db.store.items, func(it *Item) bool { return it.Name == in.Name }) {
		return nil, false
	}
	it := &Item{ID: len(db.store.items) + 1, Name: in.Name, Price: in.Price, Tags: in.Tags, SupplierID: in.SupplierID}
	if it.Tags == nil {
		it.Tags = []string{}
	}
	db.store.items = append(db.store.items, it)
	c := *it
	return &c, true
}

// suppliers answers for a whole batch of ids with one query.
func (db *DB) suppliers(ids []int) []*Supplier {
	db.store.supplierFetches.Add(1)
	db.store.mu.Lock()
	defer db.store.mu.Unlock()
	out := make([]*Supplier, len(ids))
	for i, id := range ids {
		out[i] = db.store.suppliers[id]
	}
	return out
}

// openDB is the provider of the session, with a cleanup. The same function serves a REST
// request, a gRPC call and a GraphQL operation.
//
//docs:start dependencies
func openDB(store *Store) func(context.Context, struct{}) (*DB, fastapi.Cleanup, error) {
	return func(context.Context, struct{}) (*DB, fastapi.Cleanup, error) {
		store.opened.Add(1)
		return &DB{store: store}, func(context.Context, error) error {
			store.closed.Add(1)
			return nil
		}, nil
	}
}

// currentUser turns the bearer token into a user. The security scheme reads the
// Authorization header of a REST request, of a GraphQL request and of the metadata of a
// gRPC call, and answers "Not authenticated" (401) in each when it is missing.
func currentUser(_ context.Context, in struct {
	Token Token `depends:""`
}) (CurrentUser, error) {
	u, ok := users[in.Token]
	if !ok {
		return CurrentUser{}, &fastapi.HTTPException{
			StatusCode: 401,
			Detail:     "Invalid authentication credentials",
			Headers:    map[string]string{"WWW-Authenticate": "Bearer"},
		}
	}
	return CurrentUser(u), nil
}

//docs:end dependencies

// GetItemIn is the input of getItem. The id of the item is a path parameter in REST, field 1
// of the request message in gRPC and the argument itemId in GraphQL (the name is derived
// from the path name). One tag per protocol, and the constraint is shared.
//
//docs:start handlers
//docs:start get-item
type GetItemIn struct {
	ItemID int         `path:"item_id" pb:"1" ge:"1"`
	DB     *DB         `depends:""`
	User   CurrentUser `depends:""`
}

func getItem(_ context.Context, in GetItemIn) (*Item, error) {
	it, ok := in.DB.get(in.ItemID)
	if !ok {
		// REST: 404 with {"detail": ...}; gRPC: NotFound; GraphQL: an error with code NOT_FOUND.
		return nil, fastapi.NewHTTPException(404, "Item not found")
	}
	return it, nil
}

//docs:end get-item

// ListItemsIn pages through the items. limit is a query parameter, a field of the request
// message and an argument.
type ListItemsIn struct {
	Limit int         `query:"limit" pb:"1" default:"10" ge:"1" le:"100"`
	DB    *DB         `depends:""`
	User  CurrentUser `depends:""`
}

func listItems(_ context.Context, in ListItemsIn) (*ItemPage, error) {
	items, total := in.DB.list(in.Limit)
	return &ItemPage{Items: items, Total: total}, nil
}

//docs:start create-item

// CreateItemIn has a request body. pb:"*" makes the body itself the request message of
// gRPC, and arg-less named body fields become the GraphQL argument input.
type CreateItemIn struct {
	Input NewItem     `body:"input" pb:"*"`
	DB    *DB         `depends:""`
	User  CurrentUser `depends:""`
}

func createItem(_ context.Context, in CreateItemIn) (*Item, error) {
	if !in.User.CanWrite {
		return nil, fastapi.NewHTTPException(403, "Not enough permissions")
	}
	it, ok := in.DB.create(in.Input)
	if !ok {
		return nil, fastapi.NewHTTPException(409, "Item already exists")
	}
	return it, nil
}

//docs:end create-item

//docs:start stream-items

// StreamItemsIn is the input of a stream of items.
type StreamItemsIn struct {
	Limit int         `query:"limit" pb:"1" default:"10" ge:"1" le:"100"`
	DB    *DB         `depends:""`
	User  CurrentUser `depends:""`
}

// streamItems returns a sequence: JSON lines in REST, a server stream in gRPC and a
// subscription in GraphQL.
func streamItems(ctx context.Context, in StreamItemsIn) (iter.Seq2[*Item, error], error) {
	items, _ := in.DB.list(in.Limit)
	return func(yield func(*Item, error) bool) {
		for _, it := range items {
			if ctx.Err() != nil || !yield(it, nil) {
				return
			}
		}
	}, nil
}

//docs:end stream-items

//docs:end handlers

// SupplierLoader batches the lookups of suppliers of one GraphQL operation: the provider
// makes a new one for each operation, and every resolver of the operation shares it.
//
//docs:start loader
type SupplierLoader struct {
	Suppliers *graphql.Loader[int, *Supplier]
}

func newSupplierLoader(_ context.Context, in struct {
	DB *DB `depends:""`
}) (*SupplierLoader, error) {
	return &SupplierLoader{graphql.NewLoader(func(_ context.Context, ids []int) ([]*Supplier, []error) {
		return in.DB.suppliers(ids), nil
	})}, nil
}

//docs:end loader

// newApp builds the App: the shared dependencies, then each handler on the three protocols.
//
//docs:start app
func newApp(store *Store) *fastapi.App {
	app := fastapi.New()
	//docs:start provide
	fastapi.ProvideSecurity(app, security.OAuth2PasswordBearer[Token]{TokenURL: "token"})
	fastapi.ProvideWithCleanup(app, openDB(store))
	fastapi.Provide(app, currentUser)
	fastapi.Provide(app, newSupplierLoader)
	//docs:end provide

	//docs:start register-rest
	// REST. /items/stream comes before /items/{item_id}.
	parallel := fastapi.ParallelDependencies(true)
	fastapi.Get(app, "/items/stream", streamItems, parallel)
	fastapi.Get(app, "/items/{item_id}", getItem, parallel)
	fastapi.Get(app, "/items", listItems, parallel)
	fastapi.Post(app, "/items", createItem, fastapi.Status(201))
	//docs:end register-rest

	//docs:start register-grpc
	// gRPC, code-first: the service and the messages come from the Go types.
	svc := grpcx.NewService("items.v1.ItemService", grpcx.Description("Items, over gRPC."))
	grpcx.Unary(svc, "GetItem", getItem, grpcx.ParallelDependencies(true))
	grpcx.Unary(svc, "ListItems", listItems, grpcx.ParallelDependencies(true))
	grpcx.Unary(svc, "CreateItem", createItem)
	grpcx.ServerStream(svc, "StreamItems", streamItems)
	grpcx.Of(app, grpcx.Reflection(true)).Mount(svc)
	//docs:end register-grpc

	//docs:start register-graphql
	// GraphQL: queries, a mutation and a subscription, and a field that only GraphQL has.
	gql := graphql.NewSchema()
	graphql.Query(gql, "item", getItem)
	graphql.Query(gql, "items", listItems)
	graphql.Mutation(gql, "createItem", createItem)
	graphql.Subscription(gql, "items", streamItems)
	graphql.Field[Item](gql, "supplier", func(ctx context.Context, it *Item, in struct {
		Loader *SupplierLoader `depends:""`
	}) (*Supplier, error) {
		return in.Loader.Suppliers.Load(ctx, it.SupplierID)
	})
	graphql.Mount(app, "/graphql", gql, graphql.SDLEndpoint(true))
	//docs:end register-graphql
	return app
}

//docs:end app

//docs:start main
func main() {
	// REST, GraphQL and gRPC on one port; h2c is turned on because gRPC needs HTTP/2.
	uvicorn.Main(newApp(NewStore()))
}

//docs:end main
