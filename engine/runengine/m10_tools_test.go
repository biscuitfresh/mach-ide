package runengine_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mach.dev/engine/runengine"
)

func TestM10HTTPRunnerExecutesDotHTTPFileAgainstLoopbackServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"method": r.Method,
			"path":   r.URL.Path,
			"token":  r.Header.Get("X-Mach-Token"),
		})
	}))
	defer srv.Close()

	dotHTTP := `
@token = secret-42

### Health Check
GET {{host}}/api/v1/health
X-Mach-Token: {{token}}

### Create Item
POST {{host}}/api/v1/items
Content-Type: application/json

{"name":"mach"}
`
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	resp, specs, err := runengine.RunHTTPRequestFromSource(ctx, dotHTTP, 0, map[string]string{"host": srv.URL})
	if err != nil {
		t.Fatalf("RunHTTPRequestFromSource failed: %v", err)
	}
	if len(specs) != 2 {
		t.Fatalf("expected 2 parsed requests, got %d", len(specs))
	}
	if resp.StatusCode != 200 || !strings.Contains(resp.Body, `"token":"secret-42"`) {
		t.Fatalf("unexpected HTTP response: %+v", resp)
	}
}

func TestM10DBSchemaInspectsSQLAndPureGoSQLiteHeader(t *testing.T) {
	dir := t.TempDir()
	sqlPath := filepath.Join(dir, "schema.sql")
	ddl := `
CREATE TABLE users (
	id INTEGER PRIMARY KEY,
	email TEXT NOT NULL,
	created_at TIMESTAMP
);
CREATE UNIQUE INDEX idx_users_email ON users(email);

CREATE TABLE sessions (
	token TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL
);
`
	if err := os.WriteFile(sqlPath, []byte(ddl), 0o644); err != nil {
		t.Fatalf("write schema.sql: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	rep, err := runengine.InspectDatabaseSchema(ctx, sqlPath, "", "")
	if err != nil {
		t.Fatalf("InspectDatabaseSchema sql failed: %v", err)
	}
	if !rep.Attached || rep.Driver != "sql-ddl" || len(rep.Tables) != 2 {
		t.Fatalf("unexpected SQL schema report: %+v", rep)
	}
	var foundUsers bool
	for _, tbl := range rep.Tables {
		if tbl.Name == "users" {
			foundUsers = true
			if len(tbl.Columns) != 3 || !tbl.Columns[0].PrimaryKey || len(tbl.Indexes) != 1 {
				t.Fatalf("unexpected users table: %+v", tbl)
			}
		}
	}
	if !foundUsers {
		t.Fatalf("expected users table in %+v", rep.Tables)
	}

	// Verify pure-Go SQLite binary header fallback too.
	sqlitePath := filepath.Join(dir, "app.sqlite")
	fakeSQLite := append([]byte("SQLite format 3\x00\x00\x00"), []byte("CREATE TABLE metrics (id INTEGER PRIMARY KEY, value REAL NOT NULL);")...)
	_ = os.WriteFile(sqlitePath, fakeSQLite, 0o644)
	sqRep, err := runengine.InspectDatabaseSchema(ctx, sqlitePath, "", "")
	if err != nil {
		t.Fatalf("InspectDatabaseSchema sqlite failed: %v", err)
	}
	if !sqRep.Attached || len(sqRep.Tables) != 1 || sqRep.Tables[0].Name != "metrics" {
		t.Fatalf("unexpected SQLite schema report: %+v", sqRep)
	}
}
