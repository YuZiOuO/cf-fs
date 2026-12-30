package rpc

import _ "github.com/oapi-codegen/runtime"

//go:generate bun -e "await Bun.write('bin/cf-fs-rpc.js', Bun.file(require.resolve('cf-fs/cli')))"
//go:generate sh -c "bun bin/cf-fs-rpc.js rpc --schema > openapi.json"
//go:generate go tool oapi-codegen -generate types,client -package rpc -o client_gen.go openapi.json
