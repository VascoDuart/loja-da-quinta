-- Queries of the sales module. Only this module reads or writes sales and
-- sale_items. Quantities go in and out as integer thousandths (…_milli) and
-- money as integer cents (ADR-0009).

-- Inserts the sale unless the same user already used this idempotency key.
-- No row back: the key is taken. With another transaction halfway through
-- inserting the same key, this waits for it to commit (no row) or roll back
-- (inserts).
-- name: InsertSale :one
INSERT INTO sales (user_id, payment, total_cents, vat_cents, idempotency_key, request_hash)
VALUES (sqlc.arg(user_id), sqlc.arg(payment), sqlc.arg(total_cents), sqlc.arg(vat_cents),
        sqlc.arg(idempotency_key), sqlc.arg(request_hash))
ON CONFLICT (user_id, idempotency_key) DO NOTHING
RETURNING id, number, user_id, payment, total_cents, vat_cents, status, request_hash, created_at;

-- name: GetSaleByKey :one
SELECT id, number, user_id, payment, total_cents, vat_cents, status, request_hash, created_at
FROM sales
WHERE user_id = sqlc.arg(user_id) AND idempotency_key = sqlc.arg(idempotency_key);

-- name: InsertSaleItem :exec
INSERT INTO sale_items (sale_id, product_id, product_name, unit, quantity, unit_price_cents, vat_rate,
                        line_total_cents, vat_cents)
VALUES (sqlc.arg(sale_id), sqlc.arg(product_id), sqlc.arg(product_name), sqlc.arg(unit),
        sqlc.arg(quantity_milli)::bigint::numeric / 1000, sqlc.arg(unit_price_cents), sqlc.arg(vat_rate),
        sqlc.arg(line_total_cents), sqlc.arg(vat_cents));

-- name: ListSaleItems :many
SELECT product_id, product_name, unit, (quantity * 1000)::bigint AS quantity_milli, unit_price_cents,
       vat_rate, line_total_cents, vat_cents
FROM sale_items
WHERE sale_id = sqlc.arg(sale_id)
ORDER BY product_id;

-- Locks the sale for voiding it (#16): a second void of the same sale waits
-- here and then sees it already voided.
-- name: LockSale :one
SELECT id, number, user_id, payment, total_cents, vat_cents, status, created_at
FROM sales
WHERE id = sqlc.arg(id)
FOR UPDATE;

-- name: SetSaleVoided :exec
UPDATE sales SET status = 'anulada' WHERE id = sqlc.arg(id);

-- Sales recorded in [from, to), most recent first. The caller passes the
-- bounds of a day in Lisbon, so the index on created_at serves it.
-- name: ListSalesBetween :many
SELECT id, number, user_id, payment, total_cents, vat_cents, status, created_at
FROM sales
WHERE created_at >= sqlc.arg(from_time) AND created_at < sqlc.arg(to_time)
ORDER BY created_at DESC, id;

-- Lines of several sales at once (the list of a day).
-- name: ListItemsOfSales :many
SELECT sale_id, product_id, product_name, unit, (quantity * 1000)::bigint AS quantity_milli, unit_price_cents,
       vat_rate, line_total_cents, vat_cents
FROM sale_items
WHERE sale_id = ANY(sqlc.arg(sale_ids)::uuid[])
ORDER BY sale_id, product_id;

-- Completed sales in [from, to), added up by day in Lisbon and payment method
-- (#17). Voided sales do not count. The totals of a sale are the sum of its
-- lines, already rounded line by line.
-- name: ReportSalesByDay :many
SELECT (created_at AT TIME ZONE 'Europe/Lisbon')::date AS day,
       payment,
       count(*) AS sale_count,
       sum(total_cents)::bigint AS total_cents,
       sum(vat_cents)::bigint AS vat_cents
FROM sales
WHERE status = 'concluida' AND created_at >= sqlc.arg(from_time) AND created_at < sqlc.arg(to_time)
GROUP BY 1, 2
ORDER BY 1, 2;

-- The products that sold the most, by value, in the completed sales of
-- [from, to). The name is the one on the most recent of those lines.
-- name: ReportTopProducts :many
SELECT i.product_id,
       ((array_agg(i.product_name ORDER BY s.created_at DESC, s.id))[1])::text AS product_name,
       i.unit,
       (sum(i.quantity) * 1000)::bigint AS quantity_milli,
       sum(i.line_total_cents)::bigint AS total_cents
FROM sale_items i
JOIN sales s ON s.id = i.sale_id
WHERE s.status = 'concluida' AND s.created_at >= sqlc.arg(from_time) AND s.created_at < sqlc.arg(to_time)
GROUP BY i.product_id, i.unit
ORDER BY total_cents DESC, product_name, i.product_id
LIMIT sqlc.arg(max_products);
