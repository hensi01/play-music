package server

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"play-music/internal/db"
	"play-music/internal/store"
)

// appDBURL resolves DATABASE_URL from the environment, falling back to the
// repo .env. Empty means the package-level fixtures cannot run.
func appDBURL(t *testing.T) string {
	t.Helper()
	if u := os.Getenv("DATABASE_URL"); u != "" {
		return u
	}
	return dotEnv(t)["DATABASE_URL"]
}

// testDisposableDB skips unless TEST_DATABASE_URL names a throwaway database.
// The tests using it leave rows (and storage objects) behind on failure, so it
// must never be the database the app runs on.
func testDisposableDB(t *testing.T) string {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not configured for disposable database")
	}
	if url == appDBURL(t) {
		t.Fatal("TEST_DATABASE_URL must not be the database the app runs on")
	}
	return url
}

// testSchemaPool gives the test its own schema, migrated and dropped
// automatically. Integration tests that seed fixed ids or phone numbers must
// use it: sharing the public schema makes the suite order-dependent and
// unrunnable twice against the same database.
func testSchemaPool(t *testing.T, prefix string) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	baseCfg, err := pgxpool.ParseConfig(testDisposableDB(t))
	if err != nil {
		t.Fatal(err)
	}
	base, err := pgxpool.NewWithConfig(ctx, baseCfg.Copy())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(base.Close)
	schema := prefix + "_" + store.NewID()
	if _, err := base.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = base.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	})
	baseCfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, baseCfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	return pool
}

// dotEnv parses the repo .env (repo root, reached from the package dir).
func dotEnv(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Skipf("resolve repo root: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(root, ".env"))
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return out
}
