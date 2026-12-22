-- name: ListActiveProducts :many
SELECT p.id, p.sku, p.name, p.description, p.price_cents, p.is_active, p.created_at, p.updated_at,
       COALESCE(i.available_qty, 0)::int AS available_qty,
       COALESCE(i.reserved_qty, 0)::int AS reserved_qty
FROM products p
LEFT JOIN inventory i ON i.product_id = p.id
WHERE p.is_active = TRUE
ORDER BY p.created_at DESC
LIMIT $1 OFFSET $2;

-- name: GetProductByID :one
SELECT p.id, p.sku, p.name, p.description, p.price_cents, p.is_active, p.created_at, p.updated_at,
       COALESCE(i.available_qty, 0)::int AS available_qty,
       COALESCE(i.reserved_qty, 0)::int AS reserved_qty
FROM products p
LEFT JOIN inventory i ON i.product_id = p.id
WHERE p.id = $1;

-- name: CreateProduct :one
INSERT INTO products (sku, name, description, price_cents)
VALUES ($1, $2, $3, $4)
RETURNING id, sku, name, description, price_cents, is_active, created_at, updated_at;

-- name: CreateInventory :one
INSERT INTO inventory (product_id, available_qty, reserved_qty)
VALUES ($1, $2, 0)
RETURNING product_id, available_qty, reserved_qty, updated_at;

-- name: UpdateProduct :one
UPDATE products
SET name = $2, description = $3, price_cents = $4, is_active = $5, updated_at = NOW()
WHERE id = $1
RETURNING id, sku, name, description, price_cents, is_active, created_at, updated_at;

-- name: UpdateInventoryAvailableQty :one
UPDATE inventory
SET available_qty = $2, updated_at = NOW()
WHERE product_id = $1
RETURNING product_id, available_qty, reserved_qty, updated_at;

-- name: DeactivateProduct :execrows
UPDATE products
SET is_active = FALSE, updated_at = NOW()
WHERE id = $1 AND is_active = TRUE;

