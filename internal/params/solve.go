package params

import "reflect"

// What the dependency solver of package core (P3-03) needs of the binder besides
// BindInputWith: reading the body once for the whole route, and storing the value of
// a dependency into the field of an input struct.

// ReadBody reads the request body once, as a route whose body parameters have the
// given media needs it (FastAPI: the body read at the top of get_request_handler's
// app). media and lenient are the route-wide values (the depgraph's Graph.Media and
// Graph.Lenient); the result is passed to BindInputWith for every dependant. It
// returns the failures that BindInput documents. A route without body parameters
// (BodyNone) reads nothing and returns a nil body.
func ReadBody(req Request, media BodyMedia, lenient bool) (*RequestBody, error) {
	return readBody(req, media, lenient)
}

// Set stores v in the field of the input struct root (an addressable struct value
// of the dependant that holds the reference) that the dependency was declared for
// (FastAPI: values[sub_dependant.name] = solved). The type of v must be assignable
// to the field's type.
func (r *DepRef) Set(root, v reflect.Value) {
	r.slot.of(root).Set(v)
}
