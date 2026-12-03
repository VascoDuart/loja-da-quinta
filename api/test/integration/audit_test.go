//go:build integration

package integration

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/identity"
	"github.com/VascoDuart/loja-da-quinta/api/migrations"
)

// TestAudit proves the audit log (#18, RF-16, RF-17, RNF-13) against a real
// PostgreSQL: an event in the same transaction as each change (and none when
// the change fails), the failed login without the e-mail, the search, the
// append-only table and the 90-day IP job.
func TestAudit(t *testing.T) {
	e := newEnv(t)
	gestorUser := e.createUser(t, "gestor@quinta.pt", identity.RoleGestor, pw)
	clerk := e.createUser(t, "funcionario@quinta.pt", identity.RoleFuncionario, pw)
	e.cfg.JobsToken = jobsToken
	srv := e.server(t)
	gestorToken, _ := login(t, srv, "gestor@quinta.pt")
	clerkToken, _ := login(t, srv, "funcionario@quinta.pt")
	gestor, funcionario := bearer(gestorToken), bearer(clerkToken)
	ctx := context.Background()

	count := func(action string) int {
		t.Helper()
		var n int
		if err := e.pool.QueryRow(ctx, "SELECT count(*) FROM audit_log WHERE action = $1", action).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	t.Run("the command line and the login are recorded, with the IP of the request", func(t *testing.T) {
		var actor *string
		var ip *string
		err := e.pool.QueryRow(ctx,
			"SELECT actor_id::text, host(ip) FROM audit_log WHERE action = 'user.created' AND entity_id = $1", clerk.ID.String()).
			Scan(&actor, &ip)
		if err != nil || actor != nil || ip != nil {
			t.Errorf("createuser: want one event without author nor IP, got %v %v (%v)", actor, ip, err)
		}
		err = e.pool.QueryRow(ctx,
			"SELECT actor_id::text, host(ip) FROM audit_log WHERE action = 'session.login' AND entity_id = $1", gestorUser.ID.String()).
			Scan(&actor, &ip)
		if err != nil || actor == nil || *actor != gestorUser.ID.String() || ip == nil || *ip != "127.0.0.1" {
			t.Errorf("login: want the manager from 127.0.0.1, got %v %v (%v)", actor, ip, err)
		}
	})

	t.Run("a failed login records the account and the IP, never what was typed", func(t *testing.T) {
		typed := "Gestor@Quinta.pt"
		if r := call(t, srv, "POST", "/auth/login", map[string]string{"email": typed, "password": "wrong-password-x"}, csrf); r.status != http.StatusUnauthorized {
			t.Fatalf("want 401, got %d", r.status)
		}
		if r := call(t, srv, "POST", "/auth/login", map[string]string{"email": "nobody@quinta.pt", "password": "wrong-password-x"}, csrf); r.status != http.StatusUnauthorized {
			t.Fatalf("want 401, got %d", r.status)
		}
		rows, err := e.pool.Query(ctx,
			"SELECT coalesce(entity_id, ''), host(ip), audit_log::text FROM audit_log WHERE action = 'session.login_failed' ORDER BY id")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var got []string
		for rows.Next() {
			var entityID, ip, row string
			if err := rows.Scan(&entityID, &ip, &row); err != nil {
				t.Fatal(err)
			}
			for _, secret := range []string{"wrong-password-x", "nobody@", "quinta.pt"} {
				if containsFold(row, secret) {
					t.Errorf("the audit row has %q: %s", secret, row)
				}
			}
			got = append(got, entityID+"@"+ip)
		}
		want := []string{gestorUser.ID.String() + "@127.0.0.1", "@127.0.0.1"}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("want %v, got %v", want, got)
		}
	})

	var productID string
	t.Run("a change that fails leaves no event; one that succeeds leaves exactly one", func(t *testing.T) {
		category := call(t, srv, "POST", "/categories", map[string]string{"name": "Fruta"}, gestor).body["id"]
		r := call(t, srv, "POST", "/products", product(category, "Laranja"), gestor)
		if r.status != http.StatusCreated {
			t.Fatalf("create: %d %v", r.status, r.body)
		}
		productID = r.body["id"].(string)
		if r := call(t, srv, "POST", "/products", product(category, "laranja"), gestor); r.status != http.StatusConflict {
			t.Fatalf("a repeated name must be refused: %d", r.status)
		}
		if n := count("product.created"); n != 1 {
			t.Errorf("want 1 product.created, got %d", n)
		}

		// A sale without stock rolls back, and its event with it.
		sale := saleBody("numerario", item(productID, 1000))
		if r := call(t, srv, "POST", "/sales", sale, withKey(funcionario, "audit-sale-0000001")); r.status != http.StatusConflict {
			t.Fatalf("a sale without stock must be refused: %d %v", r.status, r.body)
		}
		if n := count("sale.created"); n != 0 {
			t.Errorf("a refused sale left %d events", n)
		}
		if r := call(t, srv, "POST", "/stock/lots", lot(productID, 5000, lisbonDay(0), lisbonDay(5)), funcionario); r.status != http.StatusCreated {
			t.Fatalf("lot: %d %v", r.status, r.body)
		}
		if r := call(t, srv, "POST", "/sales", sale, withKey(funcionario, "audit-sale-0000002")); r.status != http.StatusCreated {
			t.Fatalf("sale: %d %v", r.status, r.body)
		}
		var actor string
		var total int64
		if err := e.pool.QueryRow(ctx,
			"SELECT actor_id::text, (metadata->>'totalCents')::bigint FROM audit_log WHERE action = 'sale.created'").
			Scan(&actor, &total); err != nil || actor != clerk.ID.String() || total <= 0 {
			t.Errorf("sale.created: want the clerk and the total, got %q %d (%v)", actor, total, err)
		}
		if n := count("stock_lot.created"); n != 1 {
			t.Errorf("want 1 stock_lot.created, got %d", n)
		}
	})

	t.Run("an edit records only the fields that changed, before and after", func(t *testing.T) {
		got := call(t, srv, "GET", "/products/"+productID, nil, gestor)
		in := product(got.body["categoryId"], "Laranja")
		in["priceCents"] = 321
		r := call(t, srv, "PUT", "/products/"+productID, in, with(gestor, "If-Match", got.header.Get("ETag")))
		if r.status != http.StatusOK {
			t.Fatalf("edit: %d %v", r.status, r.body)
		}
		var changes string
		if err := e.pool.QueryRow(ctx,
			"SELECT metadata->>'changes' FROM audit_log WHERE action = 'product.updated' AND entity_id = $1", productID).
			Scan(&changes); err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf(`{"priceCents": {"to": 321, "from": %v}}`, got.body["priceCents"])
		if changes != want {
			t.Errorf("want %s, got %s", want, changes)
		}
	})

	t.Run("GET /audit filters by user and entity, one page at a time", func(t *testing.T) {
		q := "/audit?entity=product&actorId=" + gestorUser.ID.String() + "&limit=1"
		r := call(t, srv, "GET", q, nil, gestor)
		if r.status != http.StatusOK {
			t.Fatalf("%d %v", r.status, r.body)
		}
		items := r.body["items"].([]any)
		first := items[0].(map[string]any)
		if len(items) != 1 || first["action"] != "product.updated" || first["ip"] != "127.0.0.1" || r.body["nextBefore"] == nil {
			t.Fatalf("first page: %v", r.body)
		}
		r = call(t, srv, "GET", fmt.Sprintf("%s&before=%.0f", q, r.body["nextBefore"]), nil, gestor)
		items = r.body["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["action"] != "product.created" || r.body["nextBefore"] != nil {
			t.Errorf("last page: %v", r.body)
		}
		// The users created on the command line have no IP (nor author), like
		// every event after 90 days.
		r = call(t, srv, "GET", "/audit?entity=user", nil, gestor)
		if r.status != http.StatusOK || len(r.body["items"].([]any)) != 2 {
			t.Fatalf("events without IP: %d %v", r.status, r.body)
		}
		for _, it := range r.body["items"].([]any) {
			if ev := it.(map[string]any); ev["ip"] != nil || ev["actorId"] != nil {
				t.Errorf("want no ip nor actorId, got %v", ev)
			}
		}
		if r := call(t, srv, "GET", "/audit?entityId=x", nil, gestor); r.status != http.StatusUnprocessableEntity {
			t.Errorf("entityId without entity: want 422, got %d", r.status)
		}
	})

	t.Run("nobody changes or deletes an event, not even the owner of the tables", func(t *testing.T) {
		for _, stmt := range []string{
			"UPDATE audit_log SET metadata = '{}'",
			"UPDATE audit_log SET ip = NULL", // all recent: not yet 90 days old
			"DELETE FROM audit_log",
			"TRUNCATE audit_log",
		} {
			_, err := e.pool.Exec(ctx, stmt)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
				t.Errorf("%s: want 42501, got %v", stmt, err)
			}
		}
	})

	t.Run("the job only clears the IPs older than 90 days, and repeating it changes nothing", func(t *testing.T) {
		for _, age := range []string{"91 days", "200 days", "89 days"} {
			if _, err := e.pool.Exec(ctx,
				`INSERT INTO audit_log (created_at, action, entity, ip, metadata)
				 VALUES (now() - $1::interval, 'session.login_failed', 'session', '198.51.100.7', '{"age": "`+age+`"}')`, age); err != nil {
				t.Fatal(err)
			}
		}
		job := map[string]string{"X-Job-Token": jobsToken}
		for i, want := range []float64{2, 0} {
			r := call(t, srv, "POST", "/jobs/audit-ip-cleanup", nil, job)
			if r.status != http.StatusOK || r.body["cleared"] != want {
				t.Errorf("call %d: want %v cleared, got %d %v", i+1, want, r.status, r.body)
			}
		}
		var withIP, cleared int
		_ = e.pool.QueryRow(ctx, "SELECT count(*) FROM audit_log WHERE metadata ? 'age' AND ip IS NOT NULL").Scan(&withIP)
		_ = e.pool.QueryRow(ctx, "SELECT count(*) FROM audit_log WHERE metadata ? 'age' AND ip IS NULL AND created_at < now() - interval '90 days'").Scan(&cleared)
		if withIP != 1 || cleared != 2 {
			t.Errorf("want the 89-day row with its IP and the 2 old ones without, got %d and %d", withIP, cleared)
		}
		if n := count("audit_log.ips_cleared"); n != 1 {
			t.Errorf("want one audit_log.ips_cleared (only the call that cleared), got %d", n)
		}
	})
}

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

// TestAuditLogPrivileges proves that the migration leaves the app role (the
// API's) with only INSERT and SELECT on audit_log, and that it can still run
// the 90-day job through the narrow audit_clear_old_ips function. The test
// PostgreSQL has no such role: it is created here with the default
// privileges of infra/postgres/init-roles.sh, before the migrations.
func TestAuditLogPrivileges(t *testing.T) {
	url := startPostgres(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	sqlDB, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sqlDB.Close() }()

	for _, stmt := range []string{
		"CREATE ROLE app",
		"CREATE ROLE other",
		"ALTER DEFAULT PRIVILEGES GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO app",
	} {
		if _, err := sqlDB.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrations.Up(ctx, sqlDB); err != nil {
		t.Fatal(err)
	}

	for priv, want := range map[string]bool{"SELECT": true, "INSERT": true, "UPDATE": false, "DELETE": false, "TRUNCATE": false} {
		var has bool
		if err := sqlDB.QueryRowContext(ctx, "SELECT has_table_privilege('app', 'audit_log', $1)", priv).Scan(&has); err != nil {
			t.Fatal(err)
		}
		if has != want {
			t.Errorf("app on audit_log, %s: want %v, got %v", priv, want, has)
		}
	}
	for role, want := range map[string]bool{"app": true, "other": false} {
		var has bool
		if err := sqlDB.QueryRowContext(ctx, "SELECT has_function_privilege($1, 'audit_clear_old_ips()', 'EXECUTE')", role).Scan(&has); err != nil {
			t.Fatal(err)
		}
		if has != want {
			t.Errorf("%s may run audit_clear_old_ips: want %v, got %v", role, want, has)
		}
	}

	// As app: the row is old enough, but a direct UPDATE is still refused;
	// the function clears it.
	if _, err := sqlDB.ExecContext(ctx,
		`INSERT INTO audit_log (created_at, action, entity, ip) VALUES (now() - interval '100 days', 'session.logout', 'session', '192.0.2.1')`); err != nil {
		t.Fatal(err)
	}
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "SET ROLE app"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, "UPDATE audit_log SET ip = NULL"); err == nil {
		t.Error("app must not UPDATE audit_log directly")
	}
	var n int64
	if err := conn.QueryRowContext(ctx, "SELECT audit_clear_old_ips()").Scan(&n); err != nil || n != 1 {
		t.Errorf("app runs the function: want 1 cleared, got %d (%v)", n, err)
	}
}
