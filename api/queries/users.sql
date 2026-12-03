-- Queries of the users module. Only this module reads or writes the users
-- table.

-- name: GetUserByEmail :one
SELECT id, email, name, password_hash, role, active, created_at, updated_at
FROM users
WHERE email = $1;

-- name: GetUserByID :one
SELECT id, email, name, password_hash, role, active, created_at, updated_at
FROM users
WHERE id = $1;

-- Locks the user for an edit, and gives the state before it (for the audit
-- log).
-- name: LockUser :one
SELECT id, email, name, password_hash, role, active, created_at, updated_at
FROM users
WHERE id = $1
FOR UPDATE;

-- name: ListUsers :many
SELECT id, email, name, password_hash, role, active, created_at, updated_at
FROM users
ORDER BY active DESC, lower(name), email;

-- name: CreateUser :one
INSERT INTO users (email, name, password_hash, role)
VALUES ($1, $2, $3, $4)
RETURNING id, email, name, password_hash, role, active, created_at, updated_at;

-- NULL fields stay as they are.
-- name: UpdateUser :one
UPDATE users SET
  name          = COALESCE(sqlc.narg('name'), name),
  role          = COALESCE(sqlc.narg('role'), role),
  active        = COALESCE(sqlc.narg('active'), active),
  password_hash = COALESCE(sqlc.narg('password_hash'), password_hash)
WHERE id = sqlc.arg('id')
RETURNING id, email, name, password_hash, role, active, created_at, updated_at;
