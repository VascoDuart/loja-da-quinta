-- Queries of the catalog module. Only this module reads or writes
-- categories, products and product_images.
--
-- Quantities go in and out as integer thousandths (low_stock_milli), like
-- money in cents (ADR-0009): there is never floating point between the
-- database and the API.

-- name: ListCategories :many
SELECT c.id, c.name, c.created_at, c.updated_at, count(p.id)::int AS product_count
FROM categories c
LEFT JOIN products p ON p.category_id = c.id
GROUP BY c.id
ORDER BY lower(c.name);

-- name: CreateCategory :one
INSERT INTO categories (name) VALUES ($1)
RETURNING id, name, created_at, updated_at;

-- Locks the category for a rename or a delete, and gives its name before the
-- change (for the audit log).
-- name: LockCategory :one
SELECT id, name FROM categories WHERE id = $1 FOR UPDATE;

-- name: RenameCategory :one
UPDATE categories SET name = $2 WHERE id = $1
RETURNING id, name, created_at, updated_at;

-- name: DeleteCategory :execrows
DELETE FROM categories WHERE id = $1;

-- name: ListProducts :many
SELECT p.id, p.category_id, c.name AS category_name, p.name, p.unit, p.price_cents, p.vat_rate,
       p.season_months, (p.low_stock * 1000)::bigint AS low_stock_milli, p.is_public, p.active,
       i.sha256 AS image_sha256, p.created_at, p.updated_at
FROM products p
JOIN categories c ON c.id = p.category_id
LEFT JOIN product_images i ON i.product_id = p.id AND i.size = 'large'
ORDER BY lower(p.name);

-- name: GetProduct :one
SELECT p.id, p.category_id, c.name AS category_name, p.name, p.unit, p.price_cents, p.vat_rate,
       p.season_months, (p.low_stock * 1000)::bigint AS low_stock_milli, p.is_public, p.active,
       i.sha256 AS image_sha256, p.created_at, p.updated_at
FROM products p
JOIN categories c ON c.id = p.category_id
LEFT JOIN product_images i ON i.product_id = p.id AND i.size = 'large'
WHERE p.id = $1;

-- name: CreateProduct :one
INSERT INTO products (category_id, name, unit, price_cents, vat_rate, season_months, low_stock, is_public, active)
VALUES (sqlc.arg(category_id), sqlc.arg(name), sqlc.arg(unit), sqlc.arg(price_cents), sqlc.arg(vat_rate),
        sqlc.arg(season_months)::smallint[], sqlc.arg(low_stock_milli)::bigint::numeric / 1000,
        sqlc.arg(is_public), sqlc.arg(active))
RETURNING id;

-- Only writes if nobody changed the product since the client read it
-- (If-Match): no row back means the product does not exist or the version is
-- another one.
-- name: UpdateProduct :one
UPDATE products SET
  category_id   = sqlc.arg(category_id),
  name          = sqlc.arg(name),
  unit          = sqlc.arg(unit),
  price_cents   = sqlc.arg(price_cents),
  vat_rate      = sqlc.arg(vat_rate),
  season_months = sqlc.arg(season_months)::smallint[],
  low_stock     = sqlc.arg(low_stock_milli)::bigint::numeric / 1000,
  is_public     = sqlc.arg(is_public),
  active        = sqlc.arg(active)
WHERE id = sqlc.arg(id) AND updated_at = sqlc.arg(expected_updated_at)
RETURNING id;

-- name: ProductExists :one
SELECT EXISTS (SELECT 1 FROM products WHERE id = $1);

-- name: DeleteProduct :execrows
DELETE FROM products WHERE id = $1;

-- Locks the product while it changes: two image uploads at the same time do
-- not leave mixed versions, and the state read before an edit or a delete
-- (for the audit log) is the one that is changed.
-- name: LockProduct :one
SELECT id FROM products WHERE id = $1 FOR UPDATE;

-- name: DeleteProductImages :execrows
DELETE FROM product_images WHERE product_id = $1;

-- name: InsertProductImage :exec
INSERT INTO product_images (product_id, size, data, width, height, sha256)
VALUES ($1, $2, $3, $4, $5, $6);

-- The public version of the image is the hash of the large version: it goes
-- in the URL and changes whenever the image changes.
-- name: GetProductImage :one
SELECT i.data, i.sha256, l.sha256 AS version
FROM product_images i
JOIN product_images l ON l.product_id = i.product_id AND l.size = 'large'
WHERE i.product_id = $1 AND i.size = $2;

-- Public catalog: only active and public products, and only the columns the
-- public may see (never VAT, low-stock threshold, active or dates). The
-- threshold only comes for the service to decide the availability; it never
-- goes out to the API.
-- name: ListPublicProducts :many
SELECT p.id, c.name AS category_name, p.name, p.unit, p.price_cents, p.season_months,
       (p.low_stock * 1000)::bigint AS low_stock_milli, i.sha256 AS image_sha256
FROM products p
JOIN categories c ON c.id = p.category_id
LEFT JOIN product_images i ON i.product_id = p.id AND i.size = 'large'
WHERE p.active AND p.is_public
ORDER BY lower(c.name), lower(p.name);
