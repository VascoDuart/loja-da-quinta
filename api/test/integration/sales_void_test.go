//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/identity"
)

// TestVoidSale proves voiding a sale (#16, UC-07) against a real PostgreSQL:
// the stock goes back to the same lots in the void's transaction, the sale is
// voided only once (also with two voids at the same time), and the manager
// lists the sales of a day.
func TestVoidSale(t *testing.T) {
	e := newEnv(t)
	manager := e.createUser(t, "gestor@quinta.pt", identity.RoleGestor, pw)
	e.createUser(t, "funcionario@quinta.pt", identity.RoleFuncionario, pw)
	srv := e.server(t)
	gestorToken, _ := login(t, srv, "gestor@quinta.pt")
	clerkToken, _ := login(t, srv, "funcionario@quinta.pt")
	gestor, funcionario := bearer(gestorToken), bearer(clerkToken)
	ctx := context.Background()

	category := call(t, srv, "POST", "/categories", map[string]string{"name": "Horta"}, gestor).body["id"]
	in := product(category, "Batata")
	in["unit"], in["priceCents"], in["lowStockMilli"] = "kg", 100, 0
	potato := call(t, srv, "POST", "/products", in, gestor).body["id"].(string)
	newLot := func(milli int64, expiresIn int) string {
		t.Helper()
		r := call(t, srv, "POST", "/stock/lots", lot(potato, milli, lisbonDay(0), lisbonDay(expiresIn)), funcionario)
		if r.status != http.StatusCreated {
			t.Fatalf("lot: %d %v", r.status, r.body)
		}
		return r.body["id"].(string)
	}
	left := func(lotID string) int64 {
		t.Helper()
		var milli int64
		if err := e.pool.QueryRow(ctx, "SELECT (qty_left * 1000)::bigint FROM stock_lots WHERE id = $1", lotID).Scan(&milli); err != nil {
			t.Fatal(err)
		}
		return milli
	}
	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		if err := e.pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	seq := 0
	sell := func(milli int64) string {
		t.Helper()
		seq++
		r := call(t, srv, "POST", "/sales", saleBody("numerario", item(potato, milli)),
			withKey(funcionario, "void-sale-"+strings.Repeat("0", 8)+string(rune('a'+seq))))
		if r.status != http.StatusCreated {
			t.Fatalf("sale: %d %v", r.status, r.body)
		}
		return r.body["id"].(string)
	}
	reason := map[string]string{"reason": "  Cliente desistiu  "}

	soon := newLot(1000, 2)
	later := newLot(5000, 5)

	t.Run("the stock goes back to the same lots, even one expired since", func(t *testing.T) {
		sale := sell(2500) // 1 kg from soon, 1,5 kg from later (FEFO)
		// The lot it came from expires before the void: it still gets its
		// kilo back (ADR-0010), it just is not sellable.
		if _, err := e.pool.Exec(ctx, "UPDATE stock_lots SET harvested_on = $2::date - 3, expires_on = $2::date - 1 WHERE id = $1",
			soon, lisbonDay(0)); err != nil {
			t.Fatal(err)
		}
		r := call(t, srv, "POST", "/sales/"+sale+"/void", reason, gestor)
		if r.status != http.StatusOK || r.body["status"] != "anulada" {
			t.Fatalf("void: %d %v", r.status, r.body)
		}
		if got := [2]int64{left(soon), left(later)}; got != [2]int64{1000, 5000} {
			t.Errorf("lots after the void (soon, later): %v", got)
		}
		if n := count(`SELECT count(*) FROM stock_movements WHERE sale_id = $1 AND type = 'anulacao'
			AND user_id = $2 AND reason = 'Cliente desistiu'`, sale, manager.ID); n != 2 {
			t.Errorf("want 2 void movements by the manager, with the trimmed reason; got %d", n)
		}
		if n := count("SELECT count(*) FROM sales WHERE id = $1 AND status = 'anulada'", sale); n != 1 {
			t.Error("the sale is not voided in the database")
		}
	})

	t.Run("a sale is voided only once", func(t *testing.T) {
		sale := sell(1000)
		if r := call(t, srv, "POST", "/sales/"+sale+"/void", reason, gestor); r.status != http.StatusOK {
			t.Fatalf("first void: %d %v", r.status, r.body)
		}
		before := left(later)
		r := call(t, srv, "POST", "/sales/"+sale+"/void", reason, gestor)
		if d, _ := r.body["detail"].(string); r.status != http.StatusConflict || !strings.Contains(d, "já foi anulada") {
			t.Fatalf("second void: %d %v", r.status, r.body)
		}
		if left(later) != before || count("SELECT count(*) FROM stock_movements WHERE sale_id = $1 AND type = 'anulacao'", sale) != 1 {
			t.Error("the second void touched the stock")
		}
	})

	t.Run("race: two voids of the same sale at once, one puts the stock back", func(t *testing.T) {
		sale := sell(2000)
		before := left(later)
		// Hold the sale so both voids are surely waiting on it at once.
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, "SELECT 1 FROM sales WHERE id = $1 FOR UPDATE", sale); err != nil {
			t.Fatal(err)
		}
		a := goCall(srv, "POST", "/sales/"+sale+"/void", reason, gestor)
		b := goCall(srv, "POST", "/sales/"+sale+"/void", reason, gestor)
		waitForLockWaits(t, e.pool, 2)
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		ra, rb := receive(t, a), receive(t, b)
		got := map[int]int{ra.status: 1}
		got[rb.status]++
		if got[http.StatusOK] != 1 || got[http.StatusConflict] != 1 {
			t.Fatalf("want one 200 and one 409: %d %v / %d %v", ra.status, ra.body, rb.status, rb.body)
		}
		if left(later) != before+2000 {
			t.Errorf("lot left %d, want %d (the stock went back once)", left(later), before+2000)
		}
	})

	t.Run("an unknown sale and a blank reason change nothing", func(t *testing.T) {
		if r := call(t, srv, "POST", "/sales/00000000-0000-4000-8000-000000000000/void", reason, gestor); r.status != http.StatusNotFound {
			t.Errorf("unknown sale: %d %v", r.status, r.body)
		}
		sale := sell(1000)
		r := call(t, srv, "POST", "/sales/"+sale+"/void", map[string]string{"reason": "   "}, gestor)
		if r.status != http.StatusUnprocessableEntity {
			t.Errorf("blank reason: %d %v", r.status, r.body)
		}
		if count("SELECT count(*) FROM sales WHERE id = $1 AND status = 'concluida'", sale) != 1 {
			t.Error("a refused void changed the sale")
		}
	})

	t.Run("the manager lists the sales of a day, most recent first", func(t *testing.T) {
		status, _, body := raw(t, srv, "GET", "/sales", nil, gestor)
		if status != http.StatusOK {
			t.Fatalf("list: %d %s", status, body)
		}
		list := decodeList(t, body)
		// Four sales so far today, three of them voided.
		if len(list) != 4 {
			t.Fatalf("want 4 sales today, got %d", len(list))
		}
		voided := 0
		for i, s := range list {
			if s["status"] == "anulada" {
				voided++
			}
			if items, _ := s["items"].([]any); len(items) != 1 {
				t.Errorf("sale %v without its line", s["number"])
			}
			if i > 0 && createdAt(t, s).After(createdAt(t, list[i-1])) {
				t.Errorf("not most recent first: %v after %v", s["createdAt"], list[i-1]["createdAt"])
			}
		}
		if voided != 3 {
			t.Errorf("want 3 voided sales, got %d", voided)
		}
		status, _, body = raw(t, srv, "GET", "/sales?date="+lisbonDay(-1), nil, gestor)
		var empty []any
		if status != http.StatusOK || json.Unmarshal(body, &empty) != nil || len(empty) != 0 {
			t.Errorf("yesterday: %d %s", status, body)
		}
	})
}

func createdAt(t *testing.T, sale map[string]any) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339Nano, sale["createdAt"].(string))
	if err != nil {
		t.Fatal(err)
	}
	return at
}
