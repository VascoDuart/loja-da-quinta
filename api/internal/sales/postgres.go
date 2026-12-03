package sales

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/auditlog"
	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/db/sqlcgen"
)

// StockLine is what a sale takes from one product, in thousandths of its unit.
type StockLine struct {
	ProductID     uuid.UUID
	QuantityMilli int64
}

// Stock takes a sale's stock, and puts it back when the sale is voided,
// inside the sale's transaction. It belongs to the inventory module, which
// owns the lots and the movements: this module never reads them. In the
// composition (internal/app) it is the inventory store.
type Stock interface {
	// TakeForSale takes the stock FEFO. A product that falls short is
	// reported as *InsufficientStockError.
	TakeForSale(ctx context.Context, tx pgx.Tx, saleID, userID uuid.UUID, lines []StockLine) error
	// ReturnSale puts back in each lot what the sale took from it, with the
	// reason of the void.
	ReturnSale(ctx context.Context, tx pgx.Tx, saleID, userID uuid.UUID, reason string) error
}

// PostgresStore implements Repo with the sqlc queries (queries/sales.sql).
// Every sale and every void is recorded in the audit log, in the same
// transaction.
type PostgresStore struct {
	pool  *pgxpool.Pool
	stock Stock
	audit auditlog.Recorder
}

// NewPostgresStore creates the store.
func NewPostgresStore(pool *pgxpool.Pool, stock Stock, audit auditlog.Recorder) *PostgresStore {
	return &PostgresStore{pool: pool, stock: stock, audit: audit}
}

var _ Repo = (*PostgresStore)(nil)

func (s *PostgresStore) Create(ctx context.Context, r NewRecord) (Sale, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Sale{}, fmt.Errorf("begin the transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // no-op after Commit
	q := sqlcgen.New(tx)
	d := r.Draft
	// The sale goes in first: a concurrent request with the same key waits
	// here, on the unique index, and never touches the stock twice.
	row, err := q.InsertSale(ctx, sqlcgen.InsertSaleParams{
		UserID: r.UserID, Payment: string(d.Payment), TotalCents: d.TotalCents, VatCents: d.VatCents,
		IdempotencyKey: r.IdempotencyKey, RequestHash: r.RequestHash,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Sale{}, errKeyTaken
	}
	if err != nil {
		return Sale{}, fmt.Errorf("insert the sale: %w", err)
	}
	lines := make([]StockLine, len(d.Lines))
	for i, l := range d.Lines {
		lines[i] = StockLine{ProductID: l.ProductID, QuantityMilli: l.QuantityMilli}
	}
	if err := s.stock.TakeForSale(ctx, tx, row.ID, r.UserID, lines); err != nil {
		return Sale{}, err
	}
	for _, l := range d.Lines {
		if err := q.InsertSaleItem(ctx, sqlcgen.InsertSaleItemParams{
			SaleID: row.ID, ProductID: l.ProductID, ProductName: l.ProductName, Unit: l.Unit,
			QuantityMilli: l.QuantityMilli, UnitPriceCents: l.UnitPriceCents, VatRate: int16(l.VatRate), //nolint:gosec // 6, 13 or 23
			LineTotalCents: l.LineTotalCents, VatCents: l.VatCents,
		}); err != nil {
			return Sale{}, fmt.Errorf("insert a sale line: %w", err)
		}
	}
	if err := s.audit.Record(ctx, tx, auditlog.Event{
		Action: "sale.created", Entity: "sale", EntityID: row.ID.String(), ActorID: r.UserID,
		Metadata: map[string]any{
			"number": row.Number, "payment": row.Payment, "totalCents": row.TotalCents, "lines": len(d.Lines),
		},
	}); err != nil {
		return Sale{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Sale{}, fmt.Errorf("commit the transaction: %w", err)
	}
	return Sale{
		ID: row.ID, Number: row.Number, UserID: row.UserID, Payment: Payment(row.Payment), Status: Status(row.Status),
		TotalCents: row.TotalCents, VatCents: row.VatCents, CreatedAt: row.CreatedAt, Lines: d.Lines,
	}, nil
}

func (s *PostgresStore) SaleByKey(ctx context.Context, userID uuid.UUID, key string) (Sale, []byte, error) {
	q := sqlcgen.New(s.pool)
	row, err := q.GetSaleByKey(ctx, sqlcgen.GetSaleByKeyParams{UserID: userID, IdempotencyKey: key})
	if errors.Is(err, pgx.ErrNoRows) {
		return Sale{}, nil, ErrSaleNotFound
	}
	if err != nil {
		return Sale{}, nil, fmt.Errorf("read the sale: %w", err)
	}
	lines, err := saleLines(ctx, q, row.ID)
	if err != nil {
		return Sale{}, nil, err
	}
	return Sale{
		ID: row.ID, Number: row.Number, UserID: row.UserID, Payment: Payment(row.Payment), Status: Status(row.Status),
		TotalCents: row.TotalCents, VatCents: row.VatCents, CreatedAt: row.CreatedAt, Lines: lines,
	}, row.RequestHash, nil
}

// Void locks the sale first and only then the lots (inside ReturnSale): two
// voids of the same sale queue on the sale, and the second one finds it
// already voided and touches nothing.
func (s *PostgresStore) Void(ctx context.Context, id, userID uuid.UUID, reason string) (Sale, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Sale{}, fmt.Errorf("begin the transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // no-op after Commit
	q := sqlcgen.New(tx)
	row, err := q.LockSale(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Sale{}, ErrSaleNotFound
	}
	if err != nil {
		return Sale{}, fmt.Errorf("lock the sale: %w", err)
	}
	if Status(row.Status) == StatusVoided {
		return Sale{}, &AlreadyVoidedError{Number: row.Number}
	}
	if err := s.stock.ReturnSale(ctx, tx, id, userID, reason); err != nil {
		return Sale{}, err
	}
	if err := q.SetSaleVoided(ctx, id); err != nil {
		return Sale{}, fmt.Errorf("mark the sale voided: %w", err)
	}
	if err := s.audit.Record(ctx, tx, auditlog.Event{
		Action: "sale.voided", Entity: "sale", EntityID: id.String(), ActorID: userID,
		Metadata: map[string]any{"number": row.Number, "totalCents": row.TotalCents, "reason": reason},
	}); err != nil {
		return Sale{}, err
	}
	lines, err := saleLines(ctx, q, id)
	if err != nil {
		return Sale{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Sale{}, fmt.Errorf("commit the transaction: %w", err)
	}
	return Sale{
		ID: row.ID, Number: row.Number, UserID: row.UserID, Payment: Payment(row.Payment), Status: StatusVoided,
		TotalCents: row.TotalCents, VatCents: row.VatCents, CreatedAt: row.CreatedAt, Lines: lines,
	}, nil
}

func (s *PostgresStore) ListBetween(ctx context.Context, from, to time.Time) ([]Sale, error) {
	q := sqlcgen.New(s.pool)
	rows, err := q.ListSalesBetween(ctx, sqlcgen.ListSalesBetweenParams{FromTime: from, ToTime: to})
	if err != nil {
		return nil, fmt.Errorf("list the sales: %w", err)
	}
	if len(rows) == 0 {
		return []Sale{}, nil
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	items, err := q.ListItemsOfSales(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read the sale lines: %w", err)
	}
	bySale := make(map[uuid.UUID][]Line, len(rows))
	for _, it := range items {
		bySale[it.SaleID] = append(bySale[it.SaleID], toLine(sqlcgen.ListSaleItemsRow{
			ProductID: it.ProductID, ProductName: it.ProductName, Unit: it.Unit, QuantityMilli: it.QuantityMilli,
			UnitPriceCents: it.UnitPriceCents, VatRate: it.VatRate, LineTotalCents: it.LineTotalCents, VatCents: it.VatCents,
		}))
	}
	out := make([]Sale, len(rows))
	for i, r := range rows {
		lines := bySale[r.ID]
		SortLines(lines)
		out[i] = Sale{
			ID: r.ID, Number: r.Number, UserID: r.UserID, Payment: Payment(r.Payment), Status: Status(r.Status),
			TotalCents: r.TotalCents, VatCents: r.VatCents, CreatedAt: r.CreatedAt, Lines: lines,
		}
	}
	return out, nil
}

// saleLines reads the lines of a sale, in the order they are shown.
func saleLines(ctx context.Context, q *sqlcgen.Queries, saleID uuid.UUID) ([]Line, error) {
	items, err := q.ListSaleItems(ctx, saleID)
	if err != nil {
		return nil, fmt.Errorf("read the sale lines: %w", err)
	}
	lines := make([]Line, len(items))
	for i, it := range items {
		lines[i] = toLine(it)
	}
	SortLines(lines)
	return lines, nil
}

func toLine(it sqlcgen.ListSaleItemsRow) Line {
	return Line{
		ProductID: it.ProductID, ProductName: it.ProductName, Unit: it.Unit, QuantityMilli: it.QuantityMilli,
		UnitPriceCents: it.UnitPriceCents, VatRate: int(it.VatRate), LineTotalCents: it.LineTotalCents, VatCents: it.VatCents,
	}
}

// ReportData reads in one read-only transaction at repeatable read, so the
// totals and the ranking see the same sales even with sales being recorded.
func (s *PostgresStore) ReportData(ctx context.Context, from, to time.Time, topProducts int) (ReportData, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return ReportData{}, fmt.Errorf("begin the transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // nothing to commit: it only reads
	q := sqlcgen.New(tx)
	days, err := q.ReportSalesByDay(ctx, sqlcgen.ReportSalesByDayParams{FromTime: from, ToTime: to})
	if err != nil {
		return ReportData{}, fmt.Errorf("add up the sales by day: %w", err)
	}
	top, err := q.ReportTopProducts(ctx, sqlcgen.ReportTopProductsParams{
		FromTime: from, ToTime: to, MaxProducts: int32(topProducts), //nolint:gosec // MaxTopProducts
	})
	if err != nil {
		return ReportData{}, fmt.Errorf("rank the products: %w", err)
	}
	data := ReportData{Days: make([]DaySales, len(days)), TopProducts: make([]ProductSales, len(top))}
	for i, d := range days {
		data.Days[i] = DaySales{
			Day: d.Day, Payment: Payment(d.Payment), SaleCount: d.SaleCount, TotalCents: d.TotalCents, VatCents: d.VatCents,
		}
	}
	for i, p := range top {
		data.TopProducts[i] = ProductSales{
			ProductID: p.ProductID, ProductName: p.ProductName, Unit: p.Unit, QuantityMilli: p.QuantityMilli, TotalCents: p.TotalCents,
		}
	}
	return data, nil
}
