// Command fastapi-go-vet is the fastapi-go vet analyzer as a program.
//
// Run it on its own:
//
//	fastapi-go-vet ./...
//
// or as a go vet tool, together with the checks of go vet:
//
//	go vet -vettool=$(which fastapi-go-vet) ./...
//
// It reports misspelled struct tags, malformed or misplaced constraint tags, path
// parameters that do not match the registered path and missing or invalid pb tags;
// see the analyzer package for the rules. The flag -root names the import path of
// the fastapi-go module (the default is github.com/shibuiwilliam/fastapi-go).
//
// FastAPI counterpart: none. Mistakes of this kind are Python exceptions at
// import time in FastAPI; here they can be found before the program runs.
package main

import (
	"golang.org/x/tools/go/analysis/singlechecker"

	"github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet/analyzer"
)

func main() { singlechecker.Main(analyzer.Analyzer) }
