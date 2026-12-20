package db

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type testUser struct {
	Id        int64     `json:"id"`
	FirstName string    `json:"first_name"`
	Age       *int      `json:"age"`
	Score     float64   `json:"score"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"created_at"`
	Ignored   string    `json:"-"`
	NoTag     string
}

func TestStructToColumns(t *testing.T) {
	qMySQL := Query{Dialect: DialectMySQL}
	cols := qMySQL.structToColumns(reflect.TypeFor[testUser]())

	want := []colDef{
		{name: "id", sqlType: "BIGINT AUTO_INCREMENT PRIMARY KEY"},
		{name: "first_name", sqlType: "VARCHAR(255)"},
		{name: "age", sqlType: "BIGINT"},
		{name: "score", sqlType: "DOUBLE PRECISION"},
		{name: "active", sqlType: "BOOLEAN"},
		{name: "created_at", sqlType: "TIMESTAMP NULL"},
		{name: "NoTag", sqlType: "VARCHAR(255)"},
	}

	if !reflect.DeepEqual(cols, want) {
		t.Fatalf("MySQL cols = %+v, want %+v", cols, want)
	}
}

func TestGoTypeToSQLPostgres(t *testing.T) {
	qPG := Query{Dialect: DialectPostgres, PKColumn: "user_id"}

	tests := []struct {
		name string
		typ  reflect.Type
		isPK bool
		want string
	}{
		{"primary key", reflect.TypeFor[int64](), true, "BIGSERIAL PRIMARY KEY"},
		{"time.Time", reflect.TypeFor[time.Time](), false, "TIMESTAMPTZ"},
		{"pointer int", reflect.TypeFor[*int](), false, "BIGINT"},
		{"uint32", reflect.TypeFor[uint32](), false, "BIGINT"},
		{"float64", reflect.TypeFor[float64](), false, "DOUBLE PRECISION"},
		{"bool", reflect.TypeFor[bool](), false, "BOOLEAN"},
		{"string", reflect.TypeFor[string](), false, "VARCHAR(255)"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := qPG.goTypeToSQL(tc.typ, tc.isPK)
			if got != tc.want {
				t.Fatalf("goTypeToSQL(%v, %v) = %q, want %q", tc.typ, tc.isPK, got, tc.want)
			}
		})
	}
}

func TestBuildCreateFromCols(t *testing.T) {
	q := Query{Dialect: DialectMySQL}
	cols := []colDef{
		{name: "id", sqlType: "BIGINT AUTO_INCREMENT PRIMARY KEY"},
		{name: "name", sqlType: "VARCHAR(255)"},
	}

	stmt := q.buildCreateFromCols("users", cols)

	if !strings.Contains(stmt, "CREATE TABLE IF NOT EXISTS users(") {
		t.Fatalf("unexpected CREATE TABLE header: %s", stmt)
	}
	if !strings.Contains(stmt, "id BIGINT AUTO_INCREMENT PRIMARY KEY,") {
		t.Fatalf("missing primary key column definition: %s", stmt)
	}
	if !strings.Contains(stmt, "name VARCHAR(255)\n);") {
		t.Fatalf("missing trailing column definition: %s", stmt)
	}
}

func TestMigrateNilConnGuards(t *testing.T) {
	q := Query{Conn: nil}
	ctx := context.Background()

	if err := q.MigrateUp(ctx, nil); !errors.Is(err, errNilConn) {
		t.Fatalf("MigrateUp error = %v, want %v", err, errNilConn)
	}
	if err := q.MigrateDown(ctx, nil); !errors.Is(err, errNilConn) {
		t.Fatalf("MigrateDown error = %v, want %v", err, errNilConn)
	}
	if _, err := q.GenerateMigration(ctx, "init", t.TempDir(), testUser{}); !errors.Is(err, errNilConn) {
		t.Fatalf("GenerateMigration error = %v, want %v", err, errNilConn)
	}
}

func TestLoadMigrations(t *testing.T) {
	dir := t.TempDir()

	files := map[string]string{
		"20261220170002_add_role.up.sql":     "ALTER TABLE users ADD COLUMN role VARCHAR(50);",
		"20261220170002_add_role.down.sql":   "ALTER TABLE users DROP COLUMN role;",
		"20261220170001_create_users.up.sql": "CREATE TABLE users (id BIGINT);",
		"README.md":                          "ignore me",
	}

	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("failed to write %s: %v", name, err)
		}
	}

	migrations, err := LoadMigrations(dir)
	if err != nil {
		t.Fatalf("LoadMigrations error = %v", err)
	}

	want := []Migration{
		{
			Id:   "20261220170001_create_users",
			Up:   "CREATE TABLE users (id BIGINT);",
			Down: "",
		},
		{
			Id:   "20261220170002_add_role",
			Up:   "ALTER TABLE users ADD COLUMN role VARCHAR(50);",
			Down: "ALTER TABLE users DROP COLUMN role;",
		},
	}

	if !reflect.DeepEqual(migrations, want) {
		t.Fatalf("LoadMigrations = %+v, want %+v", migrations, want)
	}
}

func TestMigrateSeveralDbsGuards(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	t.Run("nil refConn fails during generate step", func(t *testing.T) {
		_, _, err := MigrateSeveralDbs(ctx, nil, nil, DialectMySQL, "id", "init", dir, testUser{})
		if !errors.Is(err, errNilConn) {
			t.Fatalf("error = %v, want %v", err, errNilConn)
		}
	})
}
