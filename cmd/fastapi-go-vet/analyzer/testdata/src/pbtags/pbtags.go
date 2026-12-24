package pbtags

import (
	fastapi "github.com/shibuiwilliam/fastapi-go"
)

var _ = fastapi.New

// All fields numbered: fine.
type Good struct {
	ID   int    `path:"id" pb:"1"`
	Name string `json:"name" pb:"2"`
	Skip string `json:"skip" pb:"-"`
	Un   string // want `field Un has no pb tag`
	JSON string `json:"-"`
}

// Some fields are numbered and others are not.
type Partial struct {
	ID    int    `json:"id" pb:"1"`
	Name  string `json:"name"`                  // want `field Name has no pb tag, but other fields of Partial do: gRPC code-first needs an explicit field number`
	Extra string `json:"extra" description:"x"` // want `field Extra has no pb tag`
	priv  string
	Dep   string `depends:""`
	Meta  string `metadata:"x-token"`
	Req   *fastapi.Request
}

// No field is numbered: not a gRPC message.
type Rest struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type BadNumbers struct {
	A int `pb:"0"`         // want `pb: field number 0 is out of range \(1 to 536870911\)`
	B int `pb:"-1"`        // want `pb: "-1" is not a field number`
	C int `pb:"x"`         // want `pb: "x" is not a field number`
	D int `pb:"19500"`     // want `pb: field number 19500 is reserved \(19000 to 19999\)`
	E int `pb:"536870912"` // want `pb: field number 536870912 is out of range`
	F int `pb:"5"`
	G int `pb:"5"` // want `pb: field number 5 is already used by F`
	H int `pb:"6,whatever"`
	I int `pb:""` // want `pb: "" is not a field number`
	J int `pb:"7,optional"`
	K int `pb:"8,repeated"`
}
