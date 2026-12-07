package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/memries/memries/internal/config"
)

// shipped pins every migration that has left this repository. A catalog that
// applied one never applies it again, so editing it changes nothing on that
// catalog and leaves its schema different from a fresh one (ADR 0014).
//
// A failure here means a shipped migration was edited: undo that and add the
// change as a new file with the next number. Adding a new file fails too,
// until its hash is added below — which is the moment it counts as shipped.
var shipped = map[string]string{
	"0001_init.sql":               "e0f0fe9f041e67c811da56142872b46657009703a4693295064fcabbcbf6e731",
	"0002_index_failures.sql":     "d999c94bc253a54393028ab50b3614bc5b018c37e1ffd2e90822c2c4807b6dcb",
	"0003_drop_password_hash.sql": "3a205dd93f564bb27a3d1d781238ee43ed909f6810f65742fb189a1b3c0b1a5f",
	"0004_uploads.sql":            "38dc02c61e61c4cd40a4435c94311bc723cdf0defc692e361abe2fb46f1cadb3",
	"0005_trash.sql":              "5fa1c88a6a04de4ab80ea8b791ba2343ad014cc5e45c5733578b3f6b4be83cbd",
	"0006_fingerprint.sql":        "e1a11b596a4c374ac86a2db8babd6f89fd5fbb5f3a0bc89faaa217fdf6901bd2",
}

func embeddedMigrations(t *testing.T) fs.FS {
	t.Helper()
	sub, err := fs.Sub(migrationFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

func migrationNames(t *testing.T, fsys fs.FS) []string {
	t.Helper()
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

func TestShippedMigrationsAreNeverEdited(t *testing.T) {
	fsys := embeddedMigrations(t)
	names := migrationNames(t, fsys)
	for _, name := range names {
		body, err := fs.ReadFile(fsys, name)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(body)
		got := hex.EncodeToString(sum[:])
		want, ok := shipped[name]
		switch {
		case !ok:
			t.Errorf("%s is not pinned: add %q: %q to shipped", name, name, got)
		case got != want:
			t.Errorf("%s was edited after it shipped (sha256 %s, pinned %s): "+
				"revert it and put the change in a new migration", name, got, want)
		}
	}
	for name := range shipped {
		found := false
		for _, n := range names {
			found = found || n == name
		}
		if !found {
			t.Errorf("%s shipped and is gone: a catalog that applied it would be refused", name)
		}
	}
}

// rawSQLite opens a catalog file without migrating it, so a test can stop the
// schema at an older release.
func rawSQLite(t *testing.T, dsn string) *Store {
	t.Helper()
	sqlDB, err := sql.Open("sqlite", "file:"+dsn+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	return &Store{db: sqlDB, dialect: dialectSQLite}
}

func firstMigrations(t *testing.T, n int) fs.FS {
	t.Helper()
	fsys := embeddedMigrations(t)
	out := fstest.MapFS{}
	for _, name := range migrationNames(t, fsys)[:n] {
		body, err := fs.ReadFile(fsys, name)
		if err != nil {
			t.Fatal(err)
		}
		out[name] = &fstest.MapFile{Data: body}
	}
	return out
}

// Every release's catalog upgrades to the current schema with its rows intact,
// which is the promise that replaced "delete the catalog and reindex".
func TestCatalogFromEveryReleaseUpgrades(t *testing.T) {
	ctx := context.Background()
	total := len(migrationNames(t, embeddedMigrations(t)))
	for n := 1; n < total; n++ {
		dsn := filepath.Join(t.TempDir(), "catalog.db")
		old := rawSQLite(t, dsn)
		if err := old.migrate(ctx, firstMigrations(t, n)); err != nil {
			t.Fatalf("migrations 1..%d: %v", n, err)
		}
		u, err := old.UpsertUserByEmail(ctx, "reader@example.com", "Reader")
		if err != nil {
			t.Fatalf("after 1..%d: upsert user: %v", n, err)
		}
		if _, err := old.exec(ctx,
			`INSERT INTO sources (key, name, type, location, created_at, updated_at) VALUES ('src1', 'Photos', 'local', '/photos', 0, 0)`); err != nil {
			t.Fatalf("after 1..%d: insert source: %v", n, err)
		}
		_ = old.Close()

		s, err := Connect(ctx, &config.Config{Database: config.Database{Driver: DriverSQLite, DSN: dsn}})
		if err != nil {
			t.Fatalf("upgrade from %d: %v", n, err)
		}
		got, err := s.GetUser(ctx, u.Key)
		if err != nil || got.Name != "Reader" {
			t.Fatalf("upgrade from %d: user %+v, %v", n, got, err)
		}
		if _, err := s.GetSource(ctx, "src1"); err != nil {
			t.Fatalf("upgrade from %d: source: %v", n, err)
		}
		_ = s.Close()
	}
}

func TestRefusesACatalogFromANewerBuild(t *testing.T) {
	ctx := context.Background()
	dsn := filepath.Join(t.TempDir(), "catalog.db")
	cfg := &config.Config{Database: config.Database{Driver: DriverSQLite, DSN: dsn}}
	s, err := Connect(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.exec(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (9999, 0)`); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()

	_, err = Connect(ctx, cfg)
	if err == nil || !strings.Contains(err.Error(), "newer Memries") {
		t.Fatalf("want a refusal naming a newer build, got %v", err)
	}
}

func TestRefusesTwoMigrationsWithOneVersion(t *testing.T) {
	s := rawSQLite(t, filepath.Join(t.TempDir(), "catalog.db"))
	defer s.Close()
	err := s.migrate(context.Background(), fstest.MapFS{
		"0001_a.sql": {Data: []byte("CREATE TABLE a (x INT);")},
		"1_b.sql":    {Data: []byte("CREATE TABLE b (x INT);")},
	})
	if err == nil || !strings.Contains(err.Error(), "used twice") {
		t.Fatalf("want a duplicate-version refusal, got %v", err)
	}
}
