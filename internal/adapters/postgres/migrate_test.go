package postgres

import (
	"context"
	"testing"
)

// TestMigrationsUpDownUp verifica el criterio del paso 1: la migración corre
// desde cero en una base vacía y es reversible.
func TestMigrationsUpDownUp(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("subir: %v", err)
	}
	assertTables(t, db, true)

	if err := MigrateDownAll(ctx, db); err != nil {
		t.Fatalf("bajar: %v", err)
	}
	assertTables(t, db, false)

	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("subir de nuevo: %v", err)
	}
	assertTables(t, db, true)
}

func TestMigrateIsIdempotent(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("correr dos veces no debe fallar: %v", err)
	}
}

var registryTables = []string{
	"recommendations", "executions", "outcomes", "learnings",
	"ad_states", "ad_state_history", "video_jobs", "spend_guard",
}

func assertTables(t *testing.T, db dbQuerier, wantExist bool) {
	t.Helper()
	for _, table := range registryTables {
		var exists bool
		err := db.QueryRowContext(context.Background(),
			`SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = $1)`,
			table).Scan(&exists)
		if err != nil {
			t.Fatal(err)
		}
		if exists != wantExist {
			t.Errorf("tabla %s: existe=%v, quería %v", table, exists, wantExist)
		}
	}
}
