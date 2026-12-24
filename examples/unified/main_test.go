package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/grpcx/grpcxtest"
)

// This is the end-to-end test of the example (grpc.md 9.13, P11-09). One App serves the
// three protocols on one port, and the same request goes through REST, gRPC (the same port
// and a port of its own) and GraphQL (POST and SSE). The answers have to mean the same:
// the same item, the same validation message, the same "not found", the same refusal.

const (
	aliceToken = "alice-token" // may read and write
	bobToken   = "bob-token"   // may read
	service    = "items.v1.ItemService"
)

// world is a running App: REST and GraphQL over HTTP, gRPC on the same port, and the files
// that describe the gRPC messages (dynamic messages stand in for generated code).
type world struct {
	t     *testing.T
	store *Store
	base  string // http://host:port of the same-port server
	conn  *grpc.ClientConn
	files *protoregistry.Files
}

func newWorld(t *testing.T) *world {
	t.Helper()
	store := NewStore()
	conn := grpcxtest.NewClient(t, newApp(store))
	w := &world{t: t, store: store, base: "http://" + conn.Target(), conn: conn}
	w.files = loadFiles(t, conn, service)
	return w
}

// dedicated is a second instance of the App whose gRPC services are served by grpc-go on a
// port of their own (Server.NativeServer).
func (w *world) dedicated() (*Store, *grpc.ClientConn) {
	w.t.Helper()
	store := NewStore()
	return store, grpcxtest.NewNativeClient(w.t, newApp(store), nil)
}

// loadFiles asks the server's reflection service for the descriptors of a service, the way
// grpcurl does, so the test needs no generated code.
func loadFiles(t *testing.T, conn *grpc.ClientConn, symbol string) *protoregistry.Files {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stream, err := grpc_reflection_v1.NewServerReflectionClient(conn).ServerReflectionInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	err = stream.Send(&grpc_reflection_v1.ServerReflectionRequest{
		MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_FileContainingSymbol{FileContainingSymbol: symbol},
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := stream.Recv()
	if err != nil {
		t.Fatal(err)
	}
	_ = stream.CloseSend()
	var protos []*descriptorpb.FileDescriptorProto
	for _, raw := range resp.GetFileDescriptorResponse().GetFileDescriptorProto() {
		fd := new(descriptorpb.FileDescriptorProto)
		if err := proto.Unmarshal(raw, fd); err != nil {
			t.Fatal(err)
		}
		protos = append(protos, fd)
	}
	files := new(protoregistry.Files)
	// The reply lists a file before the files it imports, or after: build what can be built
	// until nothing is left.
	for len(protos) > 0 {
		var rest []*descriptorpb.FileDescriptorProto
		for _, fd := range protos {
			f, err := protodesc.NewFile(fd, files)
			if err != nil {
				rest = append(rest, fd)
				continue
			}
			if err := files.RegisterFile(f); err != nil {
				t.Fatal(err)
			}
		}
		if len(rest) == len(protos) {
			t.Fatalf("cannot resolve the imports of %v", rest[0].GetName())
		}
		protos = rest
	}
	return files
}

// --- REST ---------------------------------------------------------------------------------

type restResp struct {
	Status int
	Header http.Header
	Body   []byte
}

func (r restResp) JSON(t *testing.T) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(r.Body, &v); err != nil {
		t.Fatalf("body %q is not JSON: %v", r.Body, err)
	}
	return v
}

func (w *world) rest(method, path, token string, body any) restResp {
	w.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, w.base+path, rd)
	if err != nil {
		w.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		w.t.Fatal(err)
	}
	return restResp{Status: res.StatusCode, Header: res.Header, Body: b}
}

// --- GraphQL ------------------------------------------------------------------------------

func (w *world) post(token, accept string, query string, vars map[string]any) (*http.Response, error) {
	b, _ := json.Marshal(map[string]any{"query": query, "variables": vars})
	req, err := http.NewRequest(http.MethodPost, w.base+"/graphql", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return http.DefaultClient.Do(req)
}

// gql runs an operation over POST and returns the decoded {"data", "errors"} object.
func (w *world) gql(token, query string, vars map[string]any) map[string]any {
	w.t.Helper()
	res, err := w.post(token, "", query, vars)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != 200 {
		b, _ := io.ReadAll(res.Body)
		w.t.Fatalf("GraphQL answered %d: %s", res.StatusCode, b)
	}
	var out map[string]any
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		w.t.Fatal(err)
	}
	return out
}

// gqlStream runs a subscription over graphql-sse and returns the payload of each "next" event.
func (w *world) gqlStream(token, query string) []map[string]any {
	w.t.Helper()
	res, err := w.post(token, "text/event-stream", query, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		b, _ := io.ReadAll(res.Body)
		w.t.Fatalf("Content-Type %q: %s", ct, b)
	}
	var out []map[string]any
	var event string
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: ") && event == "next":
			var m map[string]any
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &m); err != nil {
				w.t.Fatal(err)
			}
			out = append(out, m)
		}
	}
	return out
}

// gqlErr returns the first error of a GraphQL answer: its message and extensions.
func gqlErr(t *testing.T, res map[string]any) (string, map[string]any) {
	t.Helper()
	errs, _ := res["errors"].([]any)
	if len(errs) == 0 {
		t.Fatalf("no errors in %v", res)
	}
	e := errs[0].(map[string]any)
	ext, _ := e["extensions"].(map[string]any)
	return e["message"].(string), ext
}

// --- gRPC ---------------------------------------------------------------------------------

func (w *world) method(name string) protoreflect.MethodDescriptor {
	w.t.Helper()
	d, err := w.files.FindDescriptorByName(service)
	if err != nil {
		w.t.Fatal(err)
	}
	m := d.(protoreflect.ServiceDescriptor).Methods().ByName(protoreflect.Name(name))
	if m == nil {
		w.t.Fatalf("no method %s", name)
	}
	return m
}

func ctxWith(token string) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	if token != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
	}
	return ctx, cancel
}

// rpc makes a unary call on conn. The request is given as JSON (protojson, field names as in
// the .proto) and the response comes back as the JSON-like value that REST sends.
func (w *world) rpc(conn *grpc.ClientConn, name, token, req string) (any, metadata.MD, error) {
	w.t.Helper()
	md := w.method(name)
	in := dynamicpb.NewMessage(md.Input())
	if err := protojson.Unmarshal([]byte(req), in); err != nil {
		w.t.Fatal(err)
	}
	out := dynamicpb.NewMessage(md.Output())
	ctx, cancel := ctxWith(token)
	defer cancel()
	var trailer metadata.MD
	err := conn.Invoke(ctx, "/"+service+"/"+name, in, out, grpc.Trailer(&trailer))
	if err != nil {
		return nil, trailer, err
	}
	return plain(out.ProtoReflect()), trailer, nil
}

func (w *world) rpcStream(conn *grpc.ClientConn, name, token, req string) ([]any, error) {
	w.t.Helper()
	md := w.method(name)
	in := dynamicpb.NewMessage(md.Input())
	if err := protojson.Unmarshal([]byte(req), in); err != nil {
		w.t.Fatal(err)
	}
	ctx, cancel := ctxWith(token)
	defer cancel()
	cs, err := conn.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true}, "/"+service+"/"+name)
	if err != nil {
		return nil, err
	}
	if err := cs.SendMsg(in); err != nil {
		return nil, err
	}
	if err := cs.CloseSend(); err != nil {
		return nil, err
	}
	var out []any
	for {
		msg := dynamicpb.NewMessage(md.Output())
		err := cs.RecvMsg(msg)
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		out = append(out, plain(msg.ProtoReflect()))
	}
}

// plain turns a message into what encoding/json gives for the same data (numbers are
// float64, every field is there), so that it can be compared with a REST answer.
func plain(m protoreflect.Message) any {
	out := map[string]any{}
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		v := m.Get(fd)
		if fd.IsList() {
			list := []any{}
			for j := range v.List().Len() {
				list = append(list, plainValue(fd, v.List().Get(j)))
			}
			out[string(fd.Name())] = list
			continue
		}
		out[string(fd.Name())] = plainValue(fd, v)
	}
	return out
}

func plainValue(fd protoreflect.FieldDescriptor, v protoreflect.Value) any {
	switch fd.Kind() {
	case protoreflect.MessageKind:
		return plain(v.Message())
	case protoreflect.StringKind:
		return v.String()
	case protoreflect.BoolKind:
		return v.Bool()
	case protoreflect.DoubleKind, protoreflect.FloatKind:
		return v.Float()
	case protoreflect.Int32Kind, protoreflect.Int64Kind, protoreflect.Sint32Kind, protoreflect.Sint64Kind,
		protoreflect.Sfixed32Kind, protoreflect.Sfixed64Kind:
		return float64(v.Int())
	default:
		return float64(v.Uint())
	}
}

func wantCode(t *testing.T, err error, code codes.Code) *status.Status {
	t.Helper()
	st, ok := status.FromError(err)
	if !ok || st.Code() != code {
		t.Fatalf("error = %v, want code %v", err, code)
	}
	return st
}

// --- helpers for comparing ---------------------------------------------------------------

// without returns a copy of the object m without the named keys.
func without(m any, keys ...string) map[string]any {
	out := map[string]any{}
	for k, v := range m.(map[string]any) {
		if !contains(keys, k) {
			out[k] = v
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func sameJSON(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		t.Errorf("%s:\n got %s\nwant %s", what, g, w)
	}
}

// --- tests --------------------------------------------------------------------------------

// The same item through the four ways in. REST and GraphQL show the cost of the item, which
// is a REST-and-GraphQL field (pb:"-"): gRPC has no such field at all.
func TestGetItemIsTheSameEverywhere(t *testing.T) {
	w := newWorld(t)
	_, nativeConn := w.dedicated()

	rest := w.rest("GET", "/items/1", aliceToken, nil)
	if rest.Status != 200 {
		t.Fatalf("REST: %d %s", rest.Status, rest.Body)
	}
	item := rest.JSON(t).(map[string]any)
	if item["name"] != "Plumbus" || item["price"] != 9.99 {
		t.Fatalf("REST item = %v", item)
	}
	if _, ok := item["cost"]; !ok {
		t.Errorf("REST has no cost: %v", item)
	}

	for name, conn := range map[string]*grpc.ClientConn{"same port": w.conn, "dedicated port": nativeConn} {
		got, _, err := w.rpc(conn, "GetItem", aliceToken, `{"item_id": 1}`)
		if err != nil {
			t.Fatalf("gRPC (%s): %v", name, err)
		}
		sameJSON(t, "gRPC ("+name+") against REST", got, without(item, "cost"))
	}

	res := w.gql(aliceToken, `{ item(itemId: 1) { id name price tags supplierId cost } }`, nil)
	if res["errors"] != nil {
		t.Fatalf("GraphQL: %v", res["errors"])
	}
	gotQL := res["data"].(map[string]any)["item"]
	sameJSON(t, "GraphQL against REST", gotQL, map[string]any{
		"id": item["id"], "name": item["name"], "price": item["price"], "tags": item["tags"],
		"supplierId": item["supplier_id"], "cost": item["cost"],
	})
}

// The same operation with a variable, the way clients send it.
func TestGraphQLVariables(t *testing.T) {
	w := newWorld(t)
	res := w.gql(aliceToken, `query($id: Int!) { item(itemId: $id) { name } }`, map[string]any{"id": 2})
	sameJSON(t, "item", res["data"], map[string]any{"item": map[string]any{"name": "Portal Gun"}})
}

func TestItemNotFound(t *testing.T) {
	w := newWorld(t)
	_, nativeConn := w.dedicated()

	rest := w.rest("GET", "/items/999", aliceToken, nil)
	if rest.Status != 404 {
		t.Fatalf("REST: %d", rest.Status)
	}
	sameJSON(t, "REST body", rest.JSON(t), map[string]any{"detail": "Item not found"})

	for name, conn := range map[string]*grpc.ClientConn{"same port": w.conn, "dedicated port": nativeConn} {
		_, _, err := w.rpc(conn, "GetItem", aliceToken, `{"item_id": 999}`)
		st := wantCode(t, err, codes.NotFound)
		if st.Message() != "Item not found" {
			t.Errorf("gRPC (%s) message = %q", name, st.Message())
		}
	}

	res := w.gql(aliceToken, `{ item(itemId: 999) { name } }`, nil)
	msg, ext := gqlErr(t, res)
	if msg != "Item not found" || ext["code"] != "NOT_FOUND" || ext["status"] != float64(404) {
		t.Errorf("GraphQL error = %q %v", msg, ext)
	}
	sameJSON(t, "data", res["data"], map[string]any{"item": nil})
}

// The constraint ge:"1" on item_id is checked by the same validator in each protocol, and the
// message is the one of pydantic everywhere.
func TestValidationErrors(t *testing.T) {
	w := newWorld(t)
	_, nativeConn := w.dedicated()
	const msg = "Input should be greater than or equal to 1"

	rest := w.rest("GET", "/items/0", aliceToken, nil)
	if rest.Status != 422 {
		t.Fatalf("REST: %d %s", rest.Status, rest.Body)
	}
	detail := rest.JSON(t).(map[string]any)["detail"].([]any)[0].(map[string]any)
	if detail["type"] != "greater_than_equal" || detail["msg"] != msg {
		t.Fatalf("REST detail = %v", detail)
	}
	sameJSON(t, "REST loc", detail["loc"], []any{"path", "item_id"})

	for name, conn := range map[string]*grpc.ClientConn{"same port": w.conn, "dedicated port": nativeConn} {
		_, _, err := w.rpc(conn, "GetItem", aliceToken, `{"item_id": 0}`)
		st := wantCode(t, err, codes.InvalidArgument)
		var violations []*errdetails.BadRequest_FieldViolation
		for _, d := range st.Details() {
			if br, ok := d.(*errdetails.BadRequest); ok {
				violations = br.GetFieldViolations()
			}
		}
		if len(violations) != 1 || violations[0].GetDescription() != msg || !strings.HasSuffix(violations[0].GetField(), "item_id") {
			t.Errorf("gRPC (%s) violations = %v (status %v)", name, violations, st)
		}
	}

	res := w.gql(aliceToken, `{ item(itemId: 0) { name } }`, nil)
	gmsg, ext := gqlErr(t, res)
	if !strings.Contains(gmsg, msg) || ext["code"] != "BAD_USER_INPUT" {
		t.Errorf("GraphQL error = %q %v", gmsg, ext)
	}

	// The request body of a mutation is validated with its own constraints (price > 0).
	bad := `{"name": "Thing", "price": -1, "tags": [], "supplier_id": 1}`
	rest = w.rest("POST", "/items", aliceToken, json.RawMessage(bad))
	if rest.Status != 422 {
		t.Fatalf("REST create: %d %s", rest.Status, rest.Body)
	}
	const priceMsg = "Input should be greater than 0"
	if d := rest.JSON(t).(map[string]any)["detail"].([]any)[0].(map[string]any); d["msg"] != priceMsg {
		t.Errorf("REST create detail = %v", d)
	}
	_, _, err := w.rpc(w.conn, "CreateItem", aliceToken, bad)
	st := wantCode(t, err, codes.InvalidArgument)
	if !strings.Contains(st.Message(), priceMsg) {
		t.Errorf("gRPC create message = %q", st.Message())
	}
	res = w.gql(aliceToken, `mutation { createItem(input: {name: "Thing", price: -1, tags: [], supplierId: 1}) { id } }`, nil)
	if gmsg, ext := gqlErr(t, res); !strings.Contains(gmsg, priceMsg) || ext["code"] != "BAD_USER_INPUT" {
		t.Errorf("GraphQL create error = %q %v", gmsg, ext)
	}
}

// No token, a token nobody knows, and a token that may not write: the same three answers.
func TestAuthenticationAndPermissions(t *testing.T) {
	w := newWorld(t)
	_, nativeConn := w.dedicated()
	create := `{"name": "Gadget", "price": 5, "tags": ["new"], "supplier_id": 1}`

	t.Run("no token", func(t *testing.T) {
		rest := w.rest("GET", "/items/1", "", nil)
		if rest.Status != 401 || rest.Header.Get("WWW-Authenticate") != "Bearer" {
			t.Fatalf("REST: %d %v", rest.Status, rest.Header)
		}
		sameJSON(t, "REST body", rest.JSON(t), map[string]any{"detail": "Not authenticated"})

		for name, conn := range map[string]*grpc.ClientConn{"same port": w.conn, "dedicated port": nativeConn} {
			_, trailer, err := w.rpc(conn, "GetItem", "", `{"item_id": 1}`)
			st := wantCode(t, err, codes.Unauthenticated)
			if st.Message() != "Not authenticated" || trailer.Get("www-authenticate")[0] != "Bearer" {
				t.Errorf("gRPC (%s): %q %v", name, st.Message(), trailer)
			}
		}
		res := w.gql("", `{ item(itemId: 1) { name } }`, nil)
		msg, ext := gqlErr(t, res)
		if msg != "Not authenticated" || ext["code"] != "UNAUTHENTICATED" || ext["status"] != float64(401) {
			t.Errorf("GraphQL: %q %v", msg, ext)
		}
	})

	t.Run("unknown token", func(t *testing.T) {
		const want = "Invalid authentication credentials"
		rest := w.rest("GET", "/items/1", "nobody", nil)
		if rest.Status != 401 || rest.Header.Get("WWW-Authenticate") != "Bearer" {
			t.Fatalf("REST: %d %v", rest.Status, rest.Header)
		}
		sameJSON(t, "REST body", rest.JSON(t), map[string]any{"detail": want})
		_, trailer, err := w.rpc(w.conn, "GetItem", "nobody", `{"item_id": 1}`)
		st := wantCode(t, err, codes.Unauthenticated)
		if st.Message() != want || trailer.Get("www-authenticate")[0] != "Bearer" {
			t.Errorf("gRPC: %q %v", st.Message(), trailer)
		}
		msg, ext := gqlErr(t, w.gql("nobody", `{ item(itemId: 1) { name } }`, nil))
		if msg != want || ext["code"] != "UNAUTHENTICATED" {
			t.Errorf("GraphQL: %q %v", msg, ext)
		}
	})

	t.Run("a reader may not write", func(t *testing.T) {
		const want = "Not enough permissions"
		rest := w.rest("POST", "/items", bobToken, json.RawMessage(create))
		if rest.Status != 403 {
			t.Fatalf("REST: %d %s", rest.Status, rest.Body)
		}
		sameJSON(t, "REST body", rest.JSON(t), map[string]any{"detail": want})
		_, _, err := w.rpc(w.conn, "CreateItem", bobToken, create)
		if st := wantCode(t, err, codes.PermissionDenied); st.Message() != want {
			t.Errorf("gRPC: %q", st.Message())
		}
		res := w.gql(bobToken, `mutation { createItem(input: {name: "Gadget", price: 5, tags: ["new"], supplierId: 1}) { id } }`, nil)
		if msg, ext := gqlErr(t, res); msg != want || ext["code"] != "FORBIDDEN" {
			t.Errorf("GraphQL: %q %v", msg, ext)
		}
		// but may read
		if got := w.rest("GET", "/items/1", bobToken, nil); got.Status != 200 {
			t.Errorf("a reader could not read: %d", got.Status)
		}
	})
}

// Creating through each protocol: the same handler, so the same stored item and the same
// conflict for a name that is taken. REST answers 201 (Status(201)), gRPC and GraphQL their
// own success.
func TestCreateItem(t *testing.T) {
	w := newWorld(t)

	rest := w.rest("POST", "/items", aliceToken, map[string]any{"name": "Gadget", "price": 5.5, "tags": []string{"new"}, "supplier_id": 2})
	if rest.Status != 201 {
		t.Fatalf("REST: %d %s", rest.Status, rest.Body)
	}
	a := rest.JSON(t).(map[string]any)

	got, _, err := w.rpc(w.conn, "CreateItem", aliceToken, `{"name": "Gizmo", "price": 5.5, "tags": ["new"], "supplier_id": 2}`)
	if err != nil {
		t.Fatal(err)
	}
	b := got.(map[string]any)

	res := w.gql(aliceToken, `mutation { createItem(input: {name: "Widget", price: 5.5, tags: ["new"], supplierId: 2}) { id name price tags supplierId } }`, nil)
	if res["errors"] != nil {
		t.Fatal(res["errors"])
	}
	c := res["data"].(map[string]any)["createItem"].(map[string]any)

	// The ids are handed out one after the other by the same store.
	if a["id"] != float64(3) || b["id"] != float64(4) || c["id"] != float64(5) {
		t.Errorf("ids = %v %v %v", a["id"], b["id"], c["id"])
	}
	for _, m := range []map[string]any{a, b, c} {
		if m["price"] != 5.5 || m["supplier_id"] != float64(2) && m["supplierId"] != float64(2) {
			t.Errorf("item = %v", m)
		}
	}

	// Each one is there for the others.
	for _, name := range []string{"Gadget", "Gizmo", "Widget"} {
		if !w.store.Has(name) {
			t.Errorf("%s is not stored", name)
		}
	}

	// A name that is taken: 409, AlreadyExists, and a GraphQL error with the status.
	rest = w.rest("POST", "/items", aliceToken, map[string]any{"name": "Gadget", "price": 1, "tags": []string{}, "supplier_id": 1})
	if rest.Status != 409 {
		t.Fatalf("REST conflict: %d", rest.Status)
	}
	_, _, err = w.rpc(w.conn, "CreateItem", aliceToken, `{"name": "Gadget", "price": 1, "supplier_id": 1}`)
	wantCode(t, err, codes.AlreadyExists)
	res = w.gql(aliceToken, `mutation { createItem(input: {name: "Gadget", price: 1, tags: [], supplierId: 1}) { id } }`, nil)
	if _, ext := gqlErr(t, res); ext["status"] != float64(409) {
		t.Errorf("GraphQL conflict: %v", ext)
	}
}

// The list: the same page in REST, gRPC and GraphQL, and the loader: GraphQL asks for the
// supplier of every item and the store is asked once for all of them.
func TestListItemsAndTheLoader(t *testing.T) {
	w := newWorld(t)

	rest := w.rest("GET", "/items?limit=10", aliceToken, nil)
	if rest.Status != 200 {
		t.Fatalf("REST: %d %s", rest.Status, rest.Body)
	}
	page := rest.JSON(t).(map[string]any)
	if n := len(page["items"].([]any)); n != 2 || page["total"] != float64(2) {
		t.Fatalf("REST page = %v", page)
	}
	got, _, err := w.rpc(w.conn, "ListItems", aliceToken, `{"limit": 10}`)
	if err != nil {
		t.Fatal(err)
	}
	items := page["items"].([]any)
	stripped := make([]any, len(items))
	for i, it := range items {
		stripped[i] = without(it, "cost")
	}
	sameJSON(t, "gRPC page", got, map[string]any{"items": stripped, "total": page["total"]})

	// the default of limit applies when it is left out
	if got := w.rest("GET", "/items", aliceToken, nil); got.Status != 200 {
		t.Errorf("REST without limit: %d", got.Status)
	}
	if _, _, err := w.rpc(w.conn, "ListItems", aliceToken, `{}`); err != nil {
		t.Errorf("gRPC without limit: %v", err)
	}
	// and the range is checked
	if got := w.rest("GET", "/items?limit=101", aliceToken, nil); got.Status != 422 {
		t.Errorf("REST limit=101: %d", got.Status)
	}
	_, _, err = w.rpc(w.conn, "ListItems", aliceToken, `{"limit": 101}`)
	wantCode(t, err, codes.InvalidArgument)

	before := w.store.SupplierFetches()
	res := w.gql(aliceToken, `{ items(limit: 10) { total items { name supplier { id name } } } }`, nil)
	if res["errors"] != nil {
		t.Fatal(res["errors"])
	}
	list := res["data"].(map[string]any)["items"].(map[string]any)["items"].([]any)
	want := []any{
		map[string]any{"name": "Plumbus", "supplier": map[string]any{"id": float64(1), "name": "Acme"}},
		map[string]any{"name": "Portal Gun", "supplier": map[string]any{"id": float64(2), "name": "Globex"}},
	}
	sameJSON(t, "GraphQL list", list, want)
	if n := w.store.SupplierFetches() - before; n != 1 {
		t.Errorf("the store was asked %d times for suppliers, want 1 (one batch)", n)
	}
}

// One sequence, three ways to watch it: JSON lines, a server stream and a subscription.
func TestStreamItems(t *testing.T) {
	w := newWorld(t)
	_, nativeConn := w.dedicated()

	req, _ := http.NewRequest("GET", w.base+"/items/stream?limit=2", nil)
	req.Header.Set("Authorization", "Bearer "+aliceToken)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var lines []any
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		lines = append(lines, m)
	}
	if res.StatusCode != 200 || len(lines) != 2 {
		t.Fatalf("REST stream: %d, %d lines", res.StatusCode, len(lines))
	}
	if ct := res.Header.Get("Content-Type"); ct != "application/jsonl" {
		t.Errorf("Content-Type = %q", ct)
	}

	var want []any
	for _, l := range lines {
		want = append(want, without(l, "cost"))
	}
	for name, conn := range map[string]*grpc.ClientConn{"same port": w.conn, "dedicated port": nativeConn} {
		got, err := w.rpcStream(conn, "StreamItems", aliceToken, `{"limit": 2}`)
		if err != nil {
			t.Fatalf("gRPC (%s): %v", name, err)
		}
		sameJSON(t, "gRPC ("+name+") stream", got, want)
	}

	events := w.gqlStream(aliceToken, `subscription { items(limit: 2) { id name } }`)
	if len(events) != 2 {
		t.Fatalf("GraphQL: %v", events)
	}
	for i, ev := range events {
		l := lines[i].(map[string]any)
		sameJSON(t, fmt.Sprint("GraphQL event ", i), ev["data"], map[string]any{"items": map[string]any{"id": l["id"], "name": l["name"]}})
	}

	// the stream needs the user too
	_, err = w.rpcStream(w.conn, "StreamItems", "", `{"limit": 2}`)
	wantCode(t, err, codes.Unauthenticated)
}

// Every request opened one database session through the provider, and every session was
// closed again by its cleanup, whatever the protocol and however the request ended.
func TestSessionsAreClosed(t *testing.T) {
	w := newWorld(t)
	_, nativeConn := w.dedicated()
	w.rest("GET", "/items/1", aliceToken, nil)
	w.rest("GET", "/items/999", aliceToken, nil)
	w.rest("GET", "/items/0", aliceToken, nil)
	_, _, _ = w.rpc(w.conn, "GetItem", aliceToken, `{"item_id": 1}`)
	_, _, _ = w.rpc(w.conn, "GetItem", aliceToken, `{"item_id": 999}`)
	_, _, _ = w.rpc(nativeConn, "GetItem", aliceToken, `{"item_id": 1}`)
	w.gql(aliceToken, `{ item(itemId: 1) { name } }`, nil)
	w.gql(aliceToken, `{ item(itemId: 999) { name } }`, nil)
	w.gqlStream(aliceToken, `subscription { items(limit: 2) { id } }`)

	deadline := time.Now().Add(5 * time.Second)
	for w.store.Sessions() != 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if open, opened := w.store.Sessions(), w.store.Opened(); open != 0 || opened < 8 {
		t.Errorf("%d sessions are still open of %d opened", open, opened)
	}
}

// What the three protocols publish about the same handler.
func TestDescriptions(t *testing.T) {
	w := newWorld(t)

	// REST: a handler that returns *Item is documented as Item (not as "Item or null").
	oa := w.rest("GET", "/openapi.json", "", nil).JSON(t).(map[string]any)
	op := oa["paths"].(map[string]any)["/items/{item_id}"].(map[string]any)["get"].(map[string]any)
	schema := op["responses"].(map[string]any)["200"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"]
	sameJSON(t, "response schema", schema, map[string]any{"$ref": "#/components/schemas/Item"})

	// GraphQL: the SDL.
	sdl := w.rest("GET", "/graphql/schema.graphql", "", nil)
	if sdl.Status != 200 {
		t.Fatalf("SDL: %d", sdl.Status)
	}
	for _, want := range []string{"item(itemId: Int!): Item", "createItem(input: NewItemInput!): Item", "supplier: Supplier", "items(limit: Int! = 10): ItemPage"} {
		if !strings.Contains(string(sdl.Body), want) {
			t.Errorf("the SDL has no %q:\n%s", want, sdl.Body)
		}
	}

	// gRPC: the .proto, from the Go types.
	files, err := grpcxProtoFiles(w)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"rpc GetItem(GetItemRequest) returns (Item);", "rpc StreamItems(StreamItemsRequest) returns (stream Item);", "rpc CreateItem(NewItem) returns (Item);"} {
		if !strings.Contains(files, want) {
			t.Errorf("the .proto has no %q:\n%s", want, files)
		}
	}
	if strings.Contains(files, "cost") {
		t.Errorf("cost (pb:\"-\") is in the .proto:\n%s", files)
	}
}

func grpcxProtoFiles(_ *world) (string, error) {
	app := newApp(NewStore())
	pf, err := grpcx.Of(app).ProtoFiles()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, f := range pf {
		b.WriteString(f.Source)
	}
	return b.String(), nil
}

// The App says it needs HTTP/2, so uvicorn turns h2c on for the port: gRPC needs it.
func TestTheAppRequiresHTTP2(t *testing.T) {
	if !newApp(NewStore()).RequiresHTTP2() {
		t.Error("RequiresHTTP2 = false")
	}
}
