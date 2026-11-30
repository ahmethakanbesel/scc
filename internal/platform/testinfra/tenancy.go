package testinfra

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
)

// CheckTenancy fails the test when a table breaks the tenancy rules (DECISIONS.md, 32). Every table
// in the public schema must either be listed in global or: have tenant_id as the first primary key
// column, enable and force row-level security, have the tenant_isolation policy with USING and WITH
// CHECK, and not let scc_app update tenant_id.
func CheckTenancy(t *testing.T, ownerURL string, global []string) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()

	rows, err := conn.Query(ctx, `
		SELECT c.relname,
		       c.relrowsecurity,
		       c.relforcerowsecurity,
		       COALESCE((SELECT a.attname FROM pg_index i JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = i.indkey[0]
		                 WHERE i.indrelid = c.oid AND i.indisprimary), ''),
		       EXISTS (SELECT 1 FROM pg_policy p WHERE p.polrelid = c.oid AND p.polname = 'tenant_isolation'
		               AND p.polqual IS NOT NULL AND p.polwithcheck IS NOT NULL),
		       EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'tenant_id' AND NOT a.attisdropped),
		       CASE WHEN EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'tenant_id')
		            THEN has_column_privilege('scc_app', c.oid, 'tenant_id', 'UPDATE') ELSE false END
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind = 'r' AND c.relname NOT LIKE 'goose_%' AND c.relname NOT LIKE 'river_%'
		ORDER BY c.relname`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var name, pkFirst string
		var rls, force, policy, hasTenant, canUpdateTenant bool
		if err := rows.Scan(&name, &rls, &force, &pkFirst, &policy, &hasTenant, &canUpdateTenant); err != nil {
			t.Fatal(err)
		}
		seen++
		if slices.Contains(global, name) {
			continue
		}
		switch {
		case !hasTenant:
			t.Errorf("%s: no tenant_id column (add it, or list the table as global)", name)
		case pkFirst != "tenant_id":
			t.Errorf("%s: tenant_id is not the first primary key column", name)
		case !rls || !force:
			t.Errorf("%s: row-level security is not enabled and forced", name)
		case !policy:
			t.Errorf("%s: no tenant_isolation policy with USING and WITH CHECK", name)
		case canUpdateTenant:
			t.Errorf("%s: scc_app may update tenant_id", name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if seen == 0 {
		t.Fatal("no tables found; were the migrations applied?")
	}
}
