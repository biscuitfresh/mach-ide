package polyglot_test

import (
	"testing"

	"mach.dev/engine/polyglot"
	"mach.dev/engine/vfs"
)

func TestM8PolyglotGraphLinksProtobufJSONRPCOpenAPIAndFFI(t *testing.T) {
	mem := vfs.NewMemFS()

	// 1. Protobuf/gRPC contract + Go server + Dart client
	_, _ = mem.WriteFileAtomic("/ws/proto/user.proto", []byte(`syntax = "proto3";
service UserService {
  rpc GetUser(GetUserRequest) returns (User);
}
`), "seed")
	_, _ = mem.WriteFileAtomic("/ws/server/user_server.go", []byte(`package server
import "context"
type UserServer struct{}
func (s *UserServer) GetUser(ctx context.Context) error { return nil }
func registerRoutes() {
	HandleFunc("/api/v1/orders", nil)
	Register("session.ping", nil)
}
//export compute_digest
func compute_digest() int { return 42 }
`), "seed")

	// 2. OpenAPI spec
	_, _ = mem.WriteFileAtomic("/ws/api/openapi.yaml", []byte(`openapi: 3.1.0
paths:
  /api/v1/orders:
    get: {}
`), "seed")

	// 3. Flutter/Dart client consuming all 4 contracts
	_, _ = mem.WriteFileAtomic("/ws/app/lib/repo.dart", []byte(`class Repo {
  Future<void> load() async {
    await grpcClient.getUser();
    await rpc.dispatchCommand('session.ping', {});
    await http.get('/api/v1/orders');
    final fn = dylib.lookupFunction<Int32 Function(), int Function()>('compute_digest');
  }
}
`), "seed")

	g, err := polyglot.BuildGraph(mem, "/ws", nil)
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}
	for _, kind := range []polyglot.BridgeKind{
		polyglot.BridgeProtobufRPC,
		polyglot.BridgeJSONRPC,
		polyglot.BridgeOpenAPI,
		polyglot.BridgeDartGoFFI,
	} {
		if g.ByKind[kind] != 1 {
			t.Fatalf("expected 1 edge for %s, got %d (all edges: %+v)", kind, g.ByKind[kind], g.Edges)
		}
	}

	// Verify Dart gRPC client line 3 (0-based line 2: `await grpcClient.getUser();`) resolves straight to Go GetUser handler!
	hits := g.ResolveAt("/ws/app/lib/repo.dart", 2, "    await grpcClient.getUser();")
	if len(hits) != 1 || hits[0].Kind != polyglot.BridgeProtobufRPC || hits[0].GoSide.Symbol != "GetUser" {
		t.Fatalf("expected Dart gRPC client -> Go GetUser handler edge, got %+v", hits)
	}
}
