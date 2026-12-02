// Package polyglot models Mach's L3 Cross-Language Symbol Graph linking Go
// backend services and Flutter/Dart client code across Protobuf/gRPC, OpenAPI,
// JSON-RPC methods, and Dart `dart:ffi` <-> Go `//export` symbols.
//
// Layer: L3 (depends only on L0-L2).
package polyglot

import "mach.dev/engine/doc"

type BridgeKind string

const (
	BridgeProtobufRPC BridgeKind = "protobuf.rpc"
	BridgeJSONRPC     BridgeKind = "jsonrpc.method"
	BridgeOpenAPI     BridgeKind = "openapi.route"
	BridgeDartGoFFI   BridgeKind = "ffi.cshared"
)

type EndpointRef struct {
	Language doc.LanguageID `json:"language"`
	Symbol   string         `json:"symbol"`
	Path     string         `json:"path"`
	Line     int            `json:"line"`
}

// CrossLangEdge connects a producer declaration (e.g. Go RPC handler) to its
// consumer call site or client stub (e.g. Flutter repository method).
type CrossLangEdge struct {
	Kind     BridgeKind  `json:"kind"`
	Contract string      `json:"contract"`
	GoSide   EndpointRef `json:"goSide"`
	DartSide EndpointRef `json:"dartSide"`
}
