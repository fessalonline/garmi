-- name: ListOrders :many
SELECT id, name FROM orders ORDER BY id;

-- name: GetOrder :one
SELECT id, name FROM orders WHERE id = $1;

-- name: CreateOrder :one
INSERT INTO orders (name) VALUES ($1) RETURNING id, name;

-- name: UpdateOrder :one
UPDATE orders SET name = $1 WHERE id = $2 RETURNING id, name;

-- name: DeleteOrder :execrows
DELETE FROM orders WHERE id = $1;
