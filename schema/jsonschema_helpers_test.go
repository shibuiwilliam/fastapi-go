package schema

import "github.com/shibuiwilliam/fastapi-go/internal/jsonx"

func jsonxParseOrdered(b []byte) (any, error) { return jsonx.ParseOrdered(b) }
