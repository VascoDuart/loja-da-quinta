package catalog

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/auditlog"
	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/db/sqlcgen"
)

// PostgresStore implements Repo and ImageStore with the sqlc queries
// (queries/catalog.sql). Every change is recorded in the audit log, in the
// same transaction.
type PostgresStore struct {
	pool  *pgxpool.Pool
	audit auditlog.Recorder
}

// NewPostgresStore creates the store.
func NewPostgresStore(pool *pgxpool.Pool, audit auditlog.Recorder) *PostgresStore {
	return &PostgresStore{pool: pool, audit: audit}
}

var (
	_ Repo       = (*PostgresStore)(nil)
	_ ImageStore = (*PostgresStore)(nil)
)

func (s *PostgresStore) q() *sqlcgen.Queries { return sqlcgen.New(s.pool) }

// inTx runs fn in a transaction: commits if fn succeeds, rolls back if not.
func (s *PostgresStore) inTx(ctx context.Context, fn func(tx pgx.Tx, q *sqlcgen.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin the transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // no-op after Commit
	if err := fn(tx, sqlcgen.New(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit the transaction: %w", err)
	}
	return nil
}

// --- Categories ------------------------------------------------------------

func (s *PostgresStore) ListCategories(ctx context.Context) ([]Category, error) {
	rows, err := s.q().ListCategories(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the categories: %w", err)
	}
	out := make([]Category, len(rows))
	for i, r := range rows {
		out[i] = Category{ID: r.ID, Name: r.Name, ProductCount: int(r.ProductCount), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	}
	return out, nil
}

func (s *PostgresStore) CreateCategory(ctx context.Context, name string) (Category, error) {
	var c Category
	err := s.inTx(ctx, func(tx pgx.Tx, q *sqlcgen.Queries) error {
		r, err := q.CreateCategory(ctx, name)
		if err != nil {
			return mapErr(err, "create the category", nil)
		}
		c = Category{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
		return s.audit.Record(ctx, tx, auditlog.Event{
			Action: "category.created", Entity: "category", EntityID: r.ID.String(),
			Metadata: map[string]any{"name": r.Name},
		})
	})
	return c, err
}

func (s *PostgresStore) RenameCategory(ctx context.Context, id uuid.UUID, name string) (Category, error) {
	var c Category
	err := s.inTx(ctx, func(tx pgx.Tx, q *sqlcgen.Queries) error {
		before, err := q.LockCategory(ctx, id)
		if err != nil {
			return mapErr(err, "read the category", nil)
		}
		r, err := q.RenameCategory(ctx, sqlcgen.RenameCategoryParams{ID: id, Name: name})
		if err != nil {
			return mapErr(err, "rename the category", nil)
		}
		c = Category{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
		changes := auditlog.Changes{}
		auditlog.Field(changes, "name", before.Name, r.Name)
		return s.audit.Record(ctx, tx, auditlog.Event{
			Action: "category.renamed", Entity: "category", EntityID: id.String(),
			Metadata: map[string]any{"changes": changes},
		})
	})
	if err != nil {
		return Category{}, err
	}
	// Renaming does not change the product count; it is read from the list.
	return s.categoryWithCount(ctx, c)
}

func (s *PostgresStore) categoryWithCount(ctx context.Context, c Category) (Category, error) {
	all, err := s.ListCategories(ctx)
	if err != nil {
		return Category{}, err
	}
	for _, x := range all {
		if x.ID == c.ID {
			return x, nil
		}
	}
	return c, nil
}

func (s *PostgresStore) DeleteCategory(ctx context.Context, id uuid.UUID) error {
	return s.inTx(ctx, func(tx pgx.Tx, q *sqlcgen.Queries) error {
		before, err := q.LockCategory(ctx, id)
		if err != nil {
			return mapErr(err, "read the category", nil)
		}
		if _, err := q.DeleteCategory(ctx, id); err != nil {
			return mapErr(err, "delete the category", ErrInUse)
		}
		return s.audit.Record(ctx, tx, auditlog.Event{
			Action: "category.deleted", Entity: "category", EntityID: id.String(),
			Metadata: map[string]any{"name": before.Name},
		})
	})
}

// --- Products --------------------------------------------------------------

func (s *PostgresStore) ListProducts(ctx context.Context) ([]Product, error) {
	rows, err := s.q().ListProducts(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the products: %w", err)
	}
	out := make([]Product, len(rows))
	for i, r := range rows {
		out[i] = productFromRow(sqlcgen.GetProductRow(r))
	}
	return out, nil
}

func (s *PostgresStore) GetProduct(ctx context.Context, id uuid.UUID) (Product, error) {
	return getProduct(ctx, s.q(), id)
}

func getProduct(ctx context.Context, q *sqlcgen.Queries, id uuid.UUID) (Product, error) {
	r, err := q.GetProduct(ctx, id)
	if err != nil {
		return Product{}, mapErr(err, "read the product", nil)
	}
	return productFromRow(r), nil
}

func (s *PostgresStore) CreateProduct(ctx context.Context, in ProductInput) (Product, error) {
	var p Product
	err := s.inTx(ctx, func(tx pgx.Tx, q *sqlcgen.Queries) error {
		id, err := q.CreateProduct(ctx, sqlcgen.CreateProductParams{
			CategoryID: in.CategoryID, Name: in.Name, Unit: string(in.Unit),
			PriceCents: int32(in.PriceCents), VatRate: int16(in.VatRate), //nolint:gosec // G115: validated before
			SeasonMonths: months(in.SeasonMonths), LowStockMilli: in.LowStockMilli,
			IsPublic: in.IsPublic, Active: in.Active,
		})
		if err != nil {
			return mapErr(err, "create the product", errNoCategory)
		}
		if p, err = getProduct(ctx, q, id); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, auditlog.Event{
			Action: "product.created", Entity: "product", EntityID: id.String(),
			Metadata: productMetadata(p),
		})
	})
	return p, err
}

func (s *PostgresStore) UpdateProduct(ctx context.Context, id uuid.UUID, expected time.Time, in ProductInput) (Product, error) {
	var p Product
	err := s.inTx(ctx, func(tx pgx.Tx, q *sqlcgen.Queries) error {
		if _, err := q.LockProduct(ctx, id); err != nil {
			return mapErr(err, "lock the product", nil)
		}
		before, err := getProduct(ctx, q, id)
		if err != nil {
			return err
		}
		_, err = q.UpdateProduct(ctx, sqlcgen.UpdateProductParams{
			ID: id, ExpectedUpdatedAt: expected,
			CategoryID: in.CategoryID, Name: in.Name, Unit: string(in.Unit),
			PriceCents: int32(in.PriceCents), VatRate: int16(in.VatRate), //nolint:gosec // G115: validated before
			SeasonMonths: months(in.SeasonMonths), LowStockMilli: in.LowStockMilli,
			IsPublic: in.IsPublic, Active: in.Active,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			// The product exists (it is locked): someone changed it since
			// the client read it.
			return ErrVersionMismatch
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.ConstraintName == lotUnitKey {
			return ErrUnitLocked
		}
		if err != nil {
			return mapErr(err, "save the product", errNoCategory)
		}
		if p, err = getProduct(ctx, q, id); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, auditlog.Event{
			Action: "product.updated", Entity: "product", EntityID: id.String(),
			Metadata: map[string]any{"name": p.Name, "changes": productChanges(before, p)},
		})
	})
	return p, err
}

func (s *PostgresStore) DeleteProduct(ctx context.Context, id uuid.UUID) error {
	return s.inTx(ctx, func(tx pgx.Tx, q *sqlcgen.Queries) error {
		if _, err := q.LockProduct(ctx, id); err != nil {
			return mapErr(err, "lock the product", nil)
		}
		before, err := getProduct(ctx, q, id)
		if err != nil {
			return err
		}
		if _, err := q.DeleteProduct(ctx, id); err != nil {
			return mapErr(err, "delete the product", ErrInUse)
		}
		return s.audit.Record(ctx, tx, auditlog.Event{
			Action: "product.deleted", Entity: "product", EntityID: id.String(),
			Metadata: productMetadata(before),
		})
	})
}

// productMetadata is what the audit log keeps of a product that was created
// or deleted.
func productMetadata(p Product) map[string]any {
	return map[string]any{
		"name": p.Name, "categoryId": p.CategoryID, "category": p.CategoryName, "unit": string(p.Unit),
		"priceCents": p.PriceCents, "vatRate": p.VatRate, "seasonMonths": p.SeasonMonths,
		"lowStockMilli": p.LowStockMilli, "isPublic": p.IsPublic, "active": p.Active,
	}
}

// productChanges are the fields of a product that an edit changed.
func productChanges(before, after Product) auditlog.Changes {
	c := auditlog.Changes{}
	auditlog.Field(c, "category", before.CategoryName, after.CategoryName)
	auditlog.Field(c, "name", before.Name, after.Name)
	auditlog.Field(c, "unit", string(before.Unit), string(after.Unit))
	auditlog.Field(c, "priceCents", before.PriceCents, after.PriceCents)
	auditlog.Field(c, "vatRate", before.VatRate, after.VatRate)
	auditlog.Slice(c, "seasonMonths", before.SeasonMonths, after.SeasonMonths)
	auditlog.Field(c, "lowStockMilli", before.LowStockMilli, after.LowStockMilli)
	auditlog.Field(c, "isPublic", before.IsPublic, after.IsPublic)
	auditlog.Field(c, "active", before.Active, after.Active)
	return c
}

func (s *PostgresStore) ListPublicProducts(ctx context.Context) ([]Product, error) {
	rows, err := s.q().ListPublicProducts(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the public catalog: %w", err)
	}
	out := make([]Product, len(rows))
	for i, r := range rows {
		p := Product{
			ProductInput: ProductInput{
				Name: r.Name, Unit: Unit(r.Unit), PriceCents: int(r.PriceCents),
				SeasonMonths: make([]int, len(r.SeasonMonths)), LowStockMilli: r.LowStockMilli,
				IsPublic: true, Active: true,
			},
			ID: r.ID, CategoryName: r.CategoryName,
		}
		for j, m := range r.SeasonMonths {
			p.SeasonMonths[j] = int(m)
		}
		if len(r.ImageSha256) > 0 {
			p.ImageVersion = hex.EncodeToString(r.ImageSha256)
		}
		out[i] = p
	}
	return out, nil
}

// --- Images ----------------------------------------------------------------

func (s *PostgresStore) Replace(ctx context.Context, productID uuid.UUID, img ProcessedImage) error {
	return s.inTx(ctx, func(tx pgx.Tx, q *sqlcgen.Queries) error {
		if _, err := q.LockProduct(ctx, productID); err != nil {
			return mapErr(err, "read the product", nil)
		}
		old, err := q.DeleteProductImages(ctx, productID)
		if err != nil {
			return fmt.Errorf("delete the old image: %w", err)
		}
		for size, v := range map[string]EncodedImage{"large": img.Large, "thumb": img.Thumb} {
			if err := q.InsertProductImage(ctx, sqlcgen.InsertProductImageParams{
				ProductID: productID, Size: size, Data: v.Data,
				Width: int32(v.Width), Height: int32(v.Height), Sha256: v.SHA256[:], //nolint:gosec // G115: at most 800
			}); err != nil {
				return fmt.Errorf("save the image: %w", err)
			}
		}
		return s.audit.Record(ctx, tx, auditlog.Event{
			Action: "product_image.replaced", Entity: "product_image", EntityID: productID.String(),
			Metadata: map[string]any{"sha256": hex.EncodeToString(img.Large.SHA256[:]), "hadImage": old > 0},
		})
	})
}

func (s *PostgresStore) Delete(ctx context.Context, productID uuid.UUID) error {
	return s.inTx(ctx, func(tx pgx.Tx, q *sqlcgen.Queries) error {
		if _, err := q.LockProduct(ctx, productID); err != nil {
			return mapErr(err, "read the product", nil)
		}
		n, err := q.DeleteProductImages(ctx, productID)
		if err != nil {
			return fmt.Errorf("delete the image: %w", err)
		}
		if n == 0 {
			return nil // nothing changed: nothing to record
		}
		return s.audit.Record(ctx, tx, auditlog.Event{
			Action: "product_image.deleted", Entity: "product_image", EntityID: productID.String(),
		})
	})
}

func (s *PostgresStore) Get(ctx context.Context, productID uuid.UUID, size string) ([]byte, []byte, []byte, error) {
	r, err := s.q().GetProductImage(ctx, sqlcgen.GetProductImageParams{ProductID: productID, Size: size})
	if err != nil {
		return nil, nil, nil, mapErr(err, "read the image", nil)
	}
	return r.Data, r.Sha256, r.Version, nil
}

// --- Conversions -----------------------------------------------------------

func productFromRow(r sqlcgen.GetProductRow) Product {
	p := Product{
		ProductInput: ProductInput{
			CategoryID: r.CategoryID, Name: r.Name, Unit: Unit(r.Unit),
			PriceCents: int(r.PriceCents), VatRate: int(r.VatRate),
			SeasonMonths: make([]int, len(r.SeasonMonths)), LowStockMilli: r.LowStockMilli,
			IsPublic: r.IsPublic, Active: r.Active,
		},
		ID: r.ID, CategoryName: r.CategoryName, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	for i, m := range r.SeasonMonths {
		p.SeasonMonths[i] = int(m)
	}
	if len(r.ImageSha256) > 0 {
		p.ImageVersion = hex.EncodeToString(r.ImageSha256)
	}
	return p
}

func months(ms []int) []int16 {
	out := make([]int16, len(ms))
	for i, m := range ms {
		out[i] = int16(m) //nolint:gosec // G115: 1 to 12, validated before
	}
	return out
}

// mapErr turns PostgreSQL errors into domain errors. onFK is what a foreign
// key violation means in this operation: when saving a product, the category
// does not exist; when deleting, something depends on the record.
func mapErr(err error, what string, onFK error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505": // unique_violation: the name is taken
			return ErrNameTaken
		case "23503": // foreign_key_violation
			if onFK != nil {
				return onFK
			}
		}
	}
	return fmt.Errorf("%s: %w", what, err)
}

// lotUnitKey is the foreign key from the lots to (product, unit) (migration
// 00005): it fails when the unit of a product with lots changes. The catalog
// never reads the lots; it only recognises the database's refusal.
const lotUnitKey = "stock_lots_product_unit_fkey"

// errNoCategory is the error of saving a product in a category that does not
// exist.
var errNoCategory = &ValidationError{Field: "categoryId", Message: "A categoria escolhida não existe."}
