module github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet

go 1.25.0

require golang.org/x/tools v0.49.0

require (
	github.com/shibuiwilliam/fastapi-go v0.0.0-00010101000000-000000000000
	golang.org/x/mod v0.39.0 // indirect
	golang.org/x/sync v0.22.0 // indirect
)

replace github.com/shibuiwilliam/fastapi-go => ../..
