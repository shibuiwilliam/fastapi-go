// Command generate-clients ports the FastAPI advanced page "Generating SDKs"
// (docs/en/docs/advanced/generate-clients.md, docs_src/generate_clients/tutorial001.py
// to tutorial004.py and tutorial004.js).
//
// A client generator (OpenAPI Generator, Hey API's openapi-ts, ...) names the methods of
// the SDK after the operationId of each operation, so what matters on this page is the
// OpenAPI document and its operationIds:
//
//   - tutorial001: no tags. The generated operationIds are create_item_items__post and
//     get_items_items__get (name, path, method), which make clumsy method names.
//   - tutorial002: the same with tags, so a client groups the methods by tag.
//   - tutorial003: fastapi.GenerateUniqueID with "<first tag>-<route name>" (the Go form of
//     generate_unique_id_function), so the operationIds are items-create_item and so on.
//   - tutorial004: a post-processing step on openapi.json that strips the "<tag>-" prefix
//     again for the client generator (RemoveTagPrefix; the Python and JavaScript scripts
//     of the page). The document keeps the unique ids; only the file that is handed to the
//     generator has the short names.
//
// Every Python tutorial file is one app constructor here; tutorials maps the tutorial number
// to it (tutorial004 has no app of its own: it post-processes the document of tutorial003).
// compat/cases/generate-clients/NNN holds the golden files (see main_test.go).
//
// Real generators are not run by the tests (they need node and the network). They were run
// by hand on the documents of these apps: Hey API's openapi-ts 0.97.3 makes
// getItemsItemsGet / createItemItemsPost for tutorial002, itemsGetItems / itemsCreateItem /
// usersCreateUser for tutorial003 and getItems / createItem / createUser for tutorial004;
// OpenAPI Generator's typescript-fetch makes ItemsApi.itemsCreateItem and so on for
// tutorial003. The tests check what the generators depend on instead: unique, stable,
// identifier-shaped operationIds.
//
//	go run ./examples/generate-clients --port 8000                       # serves tutorial003
//	go run ./examples/generate-clients remove-tag-prefix openapi.json    # tutorial004
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Item is
//
//	class Item(BaseModel):
//	    name: str
//	    price: float
//
//docs:start item
type Item struct {
	Name  string  `json:"name"`
	Price float64 `json:"price"`
}

//docs:end item

// ResponseMessage is
//
//	class ResponseMessage(BaseModel):
//	    message: str
//
//docs:start response-message
type ResponseMessage struct {
	Message string `json:"message"`
}

//docs:end response-message

// User is
//
//	class User(BaseModel):
//	    username: str
//	    email: str
//
//docs:start user
type User struct {
	Username string `json:"username"`
	Email    string `json:"email"`
}

//docs:end user

type createItemIn struct {
	Item Item `body:""`
}

type createUserIn struct {
	User User `body:""`
}

// itemsList is what get_items returns in the tutorials (the dicts of the Python page, whose
// price 3 becomes 3.0 in the response model).
func itemsList() []Item {
	return []Item{{Name: "Plumbus", Price: 3}, {Name: "Portal Gun", Price: 9001}}
}

// register adds the three operations of tutorial002 and tutorial003 (the messages differ
// from tutorial001 by the capital letter, as in the Python files).
//
//docs:start register
func register(app *fastapi.App) {
	fastapi.Post(app, "/items/", func(_ context.Context, _ createItemIn) (ResponseMessage, error) {
		return ResponseMessage{Message: "Item received"}, nil
	}, fastapi.Name("create_item"), fastapi.Tags("items"))
	fastapi.Get(app, "/items/", func(context.Context, struct{}) ([]Item, error) {
		return itemsList(), nil
	}, fastapi.Name("get_items"), fastapi.Tags("items"))
	fastapi.Post(app, "/users/", func(_ context.Context, _ createUserIn) (ResponseMessage, error) {
		return ResponseMessage{Message: "User received"}, nil
	}, fastapi.Name("create_user"), fastapi.Tags("users"))
}

//docs:end register

// tutorial001: response models for the request and the response, no tags.
func tutorial001() *fastapi.App {
	app := fastapi.New()
	//docs:start tutorial001
	fastapi.Post(app, "/items/", func(_ context.Context, _ createItemIn) (ResponseMessage, error) {
		return ResponseMessage{Message: "item received"}, nil
	}, fastapi.Name("create_item"))
	fastapi.Get(app, "/items/", func(context.Context, struct{}) ([]Item, error) {
		return itemsList(), nil
	}, fastapi.Name("get_items"))
	//docs:end tutorial001
	return app
}

// tutorial002: the same operations in the groups "items" and "users".
func tutorial002() *fastapi.App {
	app := fastapi.New()
	//docs:start tutorial002
	register(app)
	//docs:end tutorial002
	return app
}

// customGenerateUniqueID is
//
//	def custom_generate_unique_id(route: APIRoute):
//	    return f"{route.tags[0]}-{route.name}"
//
// A route without a tag has no first tag: Python raises an IndexError when it creates the
// route; here the index panics while the app is built and Build reports it as an error, so
// the missing tag is found at startup and not by the client generator.
//
//docs:start unique-id
func customGenerateUniqueID(rc fastapi.RouteContext) string {
	return rc.Tags[0] + "-" + rc.Name
}

//docs:end unique-id

// tutorial003: FastAPI(generate_unique_id_function=custom_generate_unique_id).
func tutorial003() *fastapi.App {
	//docs:start tutorial003
	app := fastapi.New(fastapi.GenerateUniqueID(customGenerateUniqueID))
	register(app)
	//docs:end tutorial003
	return app
}

// tutorials maps the tutorial number to its app; compat/cases/generate-clients/NNN holds
// the golden files (tutorial004 is a script, not an app).
var tutorials = map[string]func() *fastapi.App{"001": tutorial001, "002": tutorial002, "003": tutorial003}

// pair is one member of a JSON object, kept in document order.
type pair struct {
	key   string
	value any
}

// object is a JSON object that remembers the order of its members (a Python dict and a
// JavaScript object do; a Go map does not), so that the post-processed document keeps the
// order of the one that FastAPI served.
type object []pair

func (o object) get(key string) (any, bool) {
	for _, p := range o {
		if p.key == key {
			return p.value, true
		}
	}
	return nil, false
}

func (o object) set(key string, value any) {
	for i := range o {
		if o[i].key == key {
			o[i].value = value
		}
	}
}

func parseValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return tok, nil
	}
	if delim == '{' {
		obj := object{}
		for dec.More() {
			k, err := dec.Token()
			if err != nil {
				return nil, err
			}
			v, err := parseValue(dec)
			if err != nil {
				return nil, err
			}
			obj = append(obj, pair{k.(string), v})
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return obj, nil
	}
	arr := []any{}
	for dec.More() {
		v, err := parseValue(dec)
		if err != nil {
			return nil, err
		}
		arr = append(arr, v)
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	return arr, nil
}

func writeValue(buf *bytes.Buffer, v any, indent string) error {
	switch t := v.(type) {
	case object:
		if len(t) == 0 {
			buf.WriteString("{}")
			return nil
		}
		buf.WriteString("{\n")
		for i, p := range t {
			k, _ := json.Marshal(p.key)
			buf.WriteString(indent + "  ")
			buf.Write(k)
			buf.WriteString(": ")
			if err := writeValue(buf, p.value, indent+"  "); err != nil {
				return err
			}
			if i < len(t)-1 {
				buf.WriteByte(',')
			}
			buf.WriteByte('\n')
		}
		buf.WriteString(indent + "}")
	case []any:
		if len(t) == 0 {
			buf.WriteString("[]")
			return nil
		}
		buf.WriteString("[\n")
		for i, e := range t {
			buf.WriteString(indent + "  ")
			if err := writeValue(buf, e, indent+"  "); err != nil {
				return err
			}
			if i < len(t)-1 {
				buf.WriteByte(',')
			}
			buf.WriteByte('\n')
		}
		buf.WriteString(indent + "]")
	default:
		// Strings, numbers, booleans and null: json.Number keeps the digits as read.
		b, err := json.Marshal(t)
		if err != nil {
			return err
		}
		buf.Write(b)
	}
	return nil
}

//docs:start remove-tag-prefix

// RemoveTagPrefix is tutorial004.py / tutorial004.js: for every operation of the document
// that has tags, it removes the prefix "<first tag>-" from the operationId, so that the
// methods of a generated client are called create_item and not items-create_item. The
// result is indented with two spaces, like JSON.stringify(content, null, 2) of the
// JavaScript version; the order of the members is the one of the input.
//
// An operation without tags, or whose operationId does not start with the prefix, is left
// alone (the JavaScript script does the same; the Python script assumes every operation has
// a tag and an id with the prefix).
func RemoveTagPrefix(doc []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.UseNumber()
	root, err := parseValue(dec)
	if err != nil {
		return nil, err
	}
	top, ok := root.(object)
	if !ok {
		return nil, errors.New("openapi document is not a JSON object")
	}
	paths, _ := top.get("paths")
	pathItems, _ := paths.(object)
	for _, item := range pathItems {
		operations, ok := item.value.(object)
		if !ok {
			continue
		}
		for _, op := range operations {
			operation, ok := op.value.(object)
			if !ok {
				continue
			}
			tags, _ := operation.get("tags")
			tagList, _ := tags.([]any)
			if len(tagList) == 0 {
				continue
			}
			tag, _ := tagList[0].(string)
			id, _ := operation.get("operationId")
			operationID, _ := id.(string)
			if rest, found := strings.CutPrefix(operationID, tag+"-"); found {
				operation.set("operationId", rest)
			}
		}
	}
	var buf bytes.Buffer
	if err := writeValue(&buf, top, ""); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

//docs:end remove-tag-prefix

// removeTagPrefixFile rewrites the file in place, like the scripts of the page do with
// ./openapi.json.
func removeTagPrefixFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	out, err := RemoveTagPrefix(data)
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0o644)
}

func run(args []string, stdout io.Writer) (handled bool, err error) {
	if len(args) == 0 || args[0] != "remove-tag-prefix" {
		return false, nil
	}
	if len(args) != 2 {
		return true, errors.New("usage: generate-clients remove-tag-prefix <openapi.json>")
	}
	if err := removeTagPrefixFile(args[1]); err != nil {
		return true, err
	}
	fmt.Fprintln(stdout, "File successfully modified")
	return true, nil
}

func main() {
	if handled, err := run(os.Args[1:], os.Stdout); handled {
		if err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			os.Exit(1)
		}
		return
	}
	uvicorn.Main(tutorial003())
}
