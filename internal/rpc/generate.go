package rpc

import _ "github.com/oapi-codegen/runtime"

//go:generate sh -c "bun run ../../node_modules/cf-fs/scripts/main.ts rpc --schema > openapi.json"
//go:generate go tool oapi-codegen -generate types,client -package rpc -o client_gen.go openapi.json
