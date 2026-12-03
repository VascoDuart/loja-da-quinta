-- Queries of the auth module. Only this module reads or writes the
-- refresh_tokens table.

-- name: InsertRefreshToken :exec
INSERT INTO refresh_tokens (user_id, token_hash, family_id, expires_at)
VALUES ($1, $2, $3, $4);

-- Locks the row until the end of the transaction: two requests with the same
-- token never both rotate it.
-- name: GetRefreshTokenForUpdate :one
SELECT id, user_id, family_id, expires_at, revoked_at
FROM refresh_tokens
WHERE token_hash = $1
FOR UPDATE;

-- name: RevokeRefreshToken :exec
UPDATE refresh_tokens SET revoked_at = now()
WHERE id = $1 AND revoked_at IS NULL;

-- name: RevokeRefreshFamily :execrows
UPDATE refresh_tokens SET revoked_at = now()
WHERE family_id = $1 AND revoked_at IS NULL;

-- name: GetRefreshFamilyByHash :one
SELECT family_id, user_id FROM refresh_tokens WHERE token_hash = $1;

-- Deactivating a user, or changing their role or password, ends all their
-- sessions.
-- name: RevokeUserRefreshTokens :execrows
UPDATE refresh_tokens SET revoked_at = now()
WHERE user_id = $1 AND revoked_at IS NULL;
