package rpc

import _ "github.com/oapi-codegen/runtime"

//go:generate sh -c "bun run ../../node_modules/cf-fs/scripts/main.ts rpc --schema > openapi.json"
//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@latest -generate types,client -package rpc -o client_gen.go openapi.json
