// Package noimport does not import fastapi: its tags are not checked.
package noimport

type Row struct {
	A int    `maxlength:"3"`
	B string `query:"b" query:"c"`
	C int    `min_length:"1" gt:"x"`
}
