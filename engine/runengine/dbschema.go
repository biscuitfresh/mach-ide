package runengine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// DBColumn describes one column in a SQLite or Postgres table.
type DBColumn struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	PrimaryKey bool   `json:"primaryKey,omitempty"`
	NotNull    bool   `json:"notNull,omitempty"`
}

// DBTable describes one discovered table with columns and indexes.
type DBTable struct {
	Name    string     `json:"name"`
	Columns []DBColumn `json:"columns"`
	Indexes []string   `json:"indexes,omitempty"`
	DDL     string     `json:"ddl,omitempty"`
}

// DBSchemaReport summarizes tables/indexes discovered from a SQLite file, Postgres DSN, or SQL schema file.
type DBSchemaReport struct {
	Driver      string    `json:"driver"` // "sqlite3-cli" | "pure-go-sqlite" | "psql-cli" | "sql-ddl"
	Attached    bool      `json:"attached"`
	Source      string    `json:"source"`
	Tables      []DBTable `json:"tables"`
	QueryOutput string    `json:"queryOutput,omitempty"`
	Error       string    `json:"error,omitempty"`
}

var (
	createTableRe = regexp.MustCompile(`(?is)CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?["` + "`" + `\[]?([A-Za-z_][A-Za-z0-9_.]*)["` + "`" + `\]]?\s*\(([^;]+?)\)`)
	createIndexRe = regexp.MustCompile(`(?is)CREATE\s+(?:UNIQUE\s+)?INDEX\s+(?:IF\s+NOT\s+EXISTS\s+)?["` + "`" + `\[]?([A-Za-z_][A-Za-z0-9_.]*)["` + "`" + `\]]?\s+ON\s+["` + "`" + `\[]?([A-Za-z_][A-Za-z0-9_.]*)["` + "`" + `\]]?`)
)

// ParseSQLSchema extracts tables, columns, primary keys, and indexes from SQL DDL statements
// (compatible with both SQLite and PostgreSQL syntax).
func ParseSQLSchema(ddl string) []DBTable {
	tableMap := make(map[string]*DBTable)
	var order []string

	for _, m := range createTableRe.FindAllStringSubmatch(ddl, -1) {
		name := strings.TrimSpace(m[1])
		body := m[2]
		cols := parseColumnDefs(body)
		t := &DBTable{
			Name:    name,
			Columns: cols,
			DDL:     strings.TrimSpace(m[0]),
		}
		if _, exists := tableMap[name]; !exists {
			order = append(order, name)
		}
		tableMap[name] = t
	}

	for _, m := range createIndexRe.FindAllStringSubmatch(ddl, -1) {
		idxName := strings.TrimSpace(m[1])
		tblName := strings.TrimSpace(m[2])
		if t, ok := tableMap[tblName]; ok {
			t.Indexes = append(t.Indexes, idxName)
		}
	}

	sort.Strings(order)
	out := make([]DBTable, 0, len(order))
	for _, name := range order {
		out = append(out, *tableMap[name])
	}
	return out
}

func parseColumnDefs(body string) []DBColumn {
	parts := splitTopLevelCommas(body)
	cols := make([]DBColumn, 0, len(parts))
	for _, raw := range parts {
		def := strings.TrimSpace(raw)
		if def == "" {
			continue
		}
		upper := strings.ToUpper(def)
		if strings.HasPrefix(upper, "PRIMARY KEY") ||
			strings.HasPrefix(upper, "FOREIGN KEY") ||
			strings.HasPrefix(upper, "UNIQUE") ||
			strings.HasPrefix(upper, "CONSTRAINT") ||
			strings.HasPrefix(upper, "CHECK") {
			continue
		}
		fields := strings.Fields(def)
		if len(fields) == 0 {
			continue
		}
		colName := strings.Trim(fields[0], "\"`[]")
		colType := "TEXT"
		if len(fields) >= 2 {
			colType = strings.TrimRight(fields[1], ",")
		}
		cols = append(cols, DBColumn{
			Name:       colName,
			Type:       colType,
			PrimaryKey: strings.Contains(upper, "PRIMARY KEY"),
			NotNull:    strings.Contains(upper, "NOT NULL"),
		})
	}
	return cols
}

func splitTopLevelCommas(s string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}

// InspectDatabaseSchema inspects a `.sql` schema file, a SQLite database file (`.sqlite`/`.db`),
// or a PostgreSQL DSN (`postgres://...`), returning structured DBTable definitions and optional
// read-only query results without requiring CGo.
func InspectDatabaseSchema(ctx context.Context, path, dsn, query string) (DBSchemaReport, error) {
	cleanPath := strings.TrimSpace(path)
	cleanDSN := strings.TrimSpace(dsn)
	if cleanPath == "" && cleanDSN == "" {
		return DBSchemaReport{}, errors.New("runengine: path or dsn is required")
	}
	if strings.ContainsRune(cleanPath, '\x00') || strings.ContainsRune(cleanDSN, '\x00') {
		return DBSchemaReport{}, errors.New("runengine: path/dsn contains NUL byte")
	}

	// 1. PostgreSQL DSN via psql CLI (honest attached: false if psql is absent).
	if strings.HasPrefix(cleanDSN, "postgres://") || strings.HasPrefix(cleanDSN, "postgresql://") {
		psqlBin, err := exec.LookPath("psql")
		if err != nil {
			return DBSchemaReport{
				Driver:   "psql-cli",
				Attached: false,
				Source:   "postgres",
				Tables:   []DBTable{},
				Error:    "psql binary not found on PATH",
			}, nil
		}
		sqlIntrospect := "SELECT table_name, column_name, data_type, is_nullable FROM information_schema.columns WHERE table_schema='public' ORDER BY table_name, ordinal_position;"
		cmd := exec.CommandContext(ctx, psqlBin, cleanDSN, "-AtF", "|", "-c", sqlIntrospect)
		out, runErr := cmd.CombinedOutput()
		if runErr != nil {
			return DBSchemaReport{
				Driver:   "psql-cli",
				Attached: false,
				Source:   "postgres",
				Tables:   []DBTable{},
				Error:    strings.TrimSpace(string(out)),
			}, nil
		}
		tables := parsePostgresInfoSchema(string(out))
		rep := DBSchemaReport{
			Driver:   "psql-cli",
			Attached: true,
			Source:   "postgres",
			Tables:   tables,
		}
		if q := strings.TrimSpace(query); q != "" {
			qCmd := exec.CommandContext(ctx, psqlBin, cleanDSN, "-c", q)
			if qOut, qErr := qCmd.CombinedOutput(); qErr == nil {
				rep.QueryOutput = string(qOut)
			} else {
				rep.Error = strings.TrimSpace(string(qOut))
			}
		}
		return rep, nil
	}

	if cleanPath == "" {
		return DBSchemaReport{}, fmt.Errorf("runengine: unsupported dsn %q", cleanDSN)
	}
	abs := filepath.Clean(cleanPath)
	raw, err := os.ReadFile(abs)
	if err != nil {
		return DBSchemaReport{}, err
	}

	// 2. Binary SQLite database (`SQLite format 3\x00` magic header).
	if bytes.HasPrefix(raw, []byte("SQLite format 3\x00")) {
		if sqliteBin, lErr := exec.LookPath("sqlite3"); lErr == nil {
			schemaCmd := exec.CommandContext(ctx, sqliteBin, abs, ".schema")
			if out, sErr := schemaCmd.CombinedOutput(); sErr == nil {
				rep := DBSchemaReport{
					Driver:   "sqlite3-cli",
					Attached: true,
					Source:   abs,
					Tables:   ParseSQLSchema(string(out)),
				}
				if q := strings.TrimSpace(query); q != "" {
					qCmd := exec.CommandContext(ctx, sqliteBin, "-header", "-column", abs, q)
					if qOut, qErr := qCmd.CombinedOutput(); qErr == nil {
						rep.QueryOutput = string(qOut)
					} else {
						rep.Error = strings.TrimSpace(string(qOut))
					}
				}
				return rep, nil
			}
		}
		// Pure-Go fallback: extract embedded CREATE TABLE/INDEX DDL from sqlite_schema pages.
		printable := extractPrintableSQL(raw)
		return DBSchemaReport{
			Driver:   "pure-go-sqlite",
			Attached: true,
			Source:   abs,
			Tables:   ParseSQLSchema(printable),
		}, nil
	}

	// 3. Plain-text `.sql` schema/migration file.
	return DBSchemaReport{
		Driver:   "sql-ddl",
		Attached: true,
		Source:   abs,
		Tables:   ParseSQLSchema(string(raw)),
	}, nil
}

func parsePostgresInfoSchema(raw string) []DBTable {
	byTable := make(map[string]*DBTable)
	var order []string
	for _, ln := range strings.Split(strings.TrimSpace(raw), "\n") {
		parts := strings.Split(ln, "|")
		if len(parts) < 4 {
			continue
		}
		tName := strings.TrimSpace(parts[0])
		t, ok := byTable[tName]
		if !ok {
			t = &DBTable{Name: tName}
			byTable[tName] = t
			order = append(order, tName)
		}
		t.Columns = append(t.Columns, DBColumn{
			Name:    strings.TrimSpace(parts[1]),
			Type:    strings.TrimSpace(parts[2]),
			NotNull: strings.EqualFold(strings.TrimSpace(parts[3]), "NO"),
		})
	}
	out := make([]DBTable, 0, len(order))
	for _, name := range order {
		out = append(out, *byTable[name])
	}
	return out
}

func extractPrintableSQL(raw []byte) string {
	var b strings.Builder
	for _, ch := range raw {
		if ch >= 32 && ch <= 126 || ch == '\n' || ch == '\t' {
			b.WriteByte(ch)
		} else {
			b.WriteByte('\n')
		}
	}
	return b.String()
}
