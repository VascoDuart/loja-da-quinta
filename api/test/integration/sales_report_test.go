//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/identity"
)

// TestSalesReport proves the aggregations of the sales report (#17, UC-08)
// against a real PostgreSQL: days are days in Lisbon on both sides of
// midnight, voided sales do not count, and the totals, the payment methods
// and the ranking of products add up the lines of the sales.
func TestSalesReport(t *testing.T) {
	e := newEnv(t)
	e.createUser(t, "gestor@quinta.pt", identity.RoleGestor, pw)
	e.createUser(t, "funcionario@quinta.pt", identity.RoleFuncionario, pw)
	srv := e.server(t)
	gestorToken, _ := login(t, srv, "gestor@quinta.pt")
	clerkToken, _ := login(t, srv, "funcionario@quinta.pt")
	gestor, funcionario := bearer(gestorToken), bearer(clerkToken)
	ctx := context.Background()

	category := call(t, srv, "POST", "/categories", map[string]string{"name": "Horta"}, gestor).body["id"]
	newProduct := func(name, unit string, price int) string {
		t.Helper()
		in := product(category, name)
		in["unit"], in["priceCents"], in["lowStockMilli"] = unit, price, 0
		r := call(t, srv, "POST", "/products", in, gestor)
		if r.status != http.StatusCreated {
			t.Fatalf("product: %d %v", r.status, r.body)
		}
		id := r.body["id"].(string)
		if r := call(t, srv, "POST", "/stock/lots", lot(id, 500_000, lisbonDay(0), lisbonDay(30)), funcionario); r.status != http.StatusCreated {
			t.Fatalf("lot: %d %v", r.status, r.body)
		}
		return id
	}
	potato := newProduct("Batata", "kg", 100)
	eggs := newProduct("Ovos", "duzia", 280)

	seq := 0
	// sell records a sale and moves it to the instant at (UTC).
	sell := func(at, payment string, items ...map[string]any) string {
		t.Helper()
		seq++
		r := call(t, srv, "POST", "/sales", saleBody(payment, items...),
			withKey(funcionario, "report-sale-"+strings.Repeat("0", 8)+string(rune('a'+seq))))
		if r.status != http.StatusCreated {
			t.Fatalf("sale: %d %v", r.status, r.body)
		}
		id := r.body["id"].(string)
		if _, err := e.pool.Exec(ctx, "UPDATE sales SET created_at = $2::timestamptz WHERE id = $1", id, at); err != nil {
			t.Fatal(err)
		}
		return id
	}

	// Summer: Lisbon is UTC+1, so 23:00 UTC is already the next day.
	sell("2026-06-30T22:59:59Z", "numerario", item(potato, 50_000))                 // 30 June: outside
	sell("2026-06-30T23:00:00Z", "numerario", item(potato, 1000))                   // 1 July, 00:00: 100
	sell("2026-07-01T22:59:59Z", "mbway", item(eggs, 2000))                         // 1 July, 23:59: 560
	sell("2026-07-01T23:30:00Z", "numerario", item(potato, 2500), item(eggs, 1000)) // 2 July: 250 + 280
	voided := sell("2026-07-02T10:00:00Z", "mbway", item(potato, 40_000))           // voided: does not count
	sell("2026-07-02T23:00:00Z", "numerario", item(potato, 30_000))                 // 3 July: outside
	// Winter: Lisbon is UTC, so 23:30 UTC is still the same day.
	sell("2026-01-15T23:30:00Z", "mbway", item(potato, 3000)) // 15 January: 300

	if r := call(t, srv, "POST", "/sales/"+voided+"/void", map[string]string{"reason": "Engano"}, gestor); r.status != http.StatusOK {
		t.Fatalf("void: %d %v", r.status, r.body)
	}
	// A later sale with the product renamed: the report shows the new name.
	if _, err := e.pool.Exec(ctx, `UPDATE sale_items SET product_name = 'Batata nova'
		WHERE product_id = $1 AND sale_id IN (SELECT id FROM sales WHERE created_at = '2026-07-01T23:30:00Z')`, potato); err != nil {
		t.Fatal(err)
	}

	report := func(query string) string {
		t.Helper()
		r := call(t, srv, "GET", "/reports/sales?"+query, nil, gestor)
		if r.status != http.StatusOK {
			t.Fatalf("report %s: %d %v", query, r.status, r.body)
		}
		delete(r.body, "topProducts")
		b, err := json.Marshal(r.body)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	t.Run("days in Lisbon, without the voided sale", func(t *testing.T) {
		got := report("from=2026-07-01&to=2026-07-02&groupBy=day")
		// VAT at 6% of each line: 100 → 6, 560 → 32, 250 → 14, 280 → 16.
		want := `{"from":"2026-07-01","groupBy":"day",` +
			`"payments":[{"payment":"numerario","saleCount":2,"totalCents":630},{"payment":"mbway","saleCount":1,"totalCents":560}],` +
			`"periods":[{"saleCount":2,"start":"2026-07-01","totalCents":660,"vatCents":38},` +
			`{"saleCount":1,"start":"2026-07-02","totalCents":530,"vatCents":30}],` +
			`"to":"2026-07-02","totals":{"saleCount":3,"totalCents":1190,"vatCents":68}}`
		if got != want {
			t.Errorf("report:\n got %s\nwant %s", got, want)
		}
	})

	t.Run("a winter evening stays on its day", func(t *testing.T) {
		got := report("from=2026-01-15&to=2026-01-15&groupBy=day")
		if !strings.Contains(got, `"totals":{"saleCount":1,"totalCents":300,"vatCents":17}`) {
			t.Errorf("report: %s", got)
		}
	})

	t.Run("months only count the days of the range", func(t *testing.T) {
		got := report("from=2026-06-30&to=2026-07-01&groupBy=month")
		want := `"periods":[{"saleCount":1,"start":"2026-06-01","totalCents":5000,"vatCents":283},` +
			`{"saleCount":2,"start":"2026-07-01","totalCents":660,"vatCents":38}]`
		if !strings.Contains(got, want) {
			t.Errorf("report: %s", got)
		}
	})

	t.Run("products ranked by value, with their latest name", func(t *testing.T) {
		r := call(t, srv, "GET", "/reports/sales?from=2026-07-01&to=2026-07-02&groupBy=week", nil, gestor)
		got, err := json.Marshal(r.body["topProducts"])
		if err != nil {
			t.Fatal(err)
		}
		want := `[{"productId":"` + eggs + `","productName":"Ovos","quantityMilli":3000,"totalCents":840,"unit":"duzia"},` +
			`{"productId":"` + potato + `","productName":"Batata nova","quantityMilli":3500,"totalCents":350,"unit":"kg"}]`
		if string(got) != want {
			t.Errorf("top products:\n got %s\nwant %s", got, want)
		}
	})

	t.Run("a range the wrong way round is refused", func(t *testing.T) {
		r := call(t, srv, "GET", "/reports/sales?from=2026-07-02&to=2026-07-01&groupBy=day", nil, gestor)
		if r.status != http.StatusUnprocessableEntity {
			t.Errorf("%d %v", r.status, r.body)
		}
	})
}
