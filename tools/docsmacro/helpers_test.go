package main

import "github.com/shibuiwilliam/fastapi-go/tools/internal/docsfmt"

func sourceHashOf(src string) string { return docsfmt.SourceHash(src) }
