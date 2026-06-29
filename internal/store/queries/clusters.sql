-- name: ListClusters :many
SELECT c.id, c.name, c.instance_name, c.replication_user, c.cred_backend, c.created_at,
       COUNT(n.id)::BIGINT AS node_count
FROM clusters c
LEFT JOIN cluster_nodes n ON n.cluster_id = c.id
GROUP BY c.id
ORDER BY c.name;

-- name: GetClusterByName :one
SELECT id, name, instance_name, mysql_port, replication_user, management_user, monitor_user,
       cred_backend, vault_db_repl_role, vault_db_mgmt_role, created_at, updated_at
FROM clusters
WHERE name = $1;

-- name: GetClusterByID :one
SELECT id, name, instance_name, mysql_port, replication_user, management_user, monitor_user,
       cred_backend, vault_db_repl_role, vault_db_mgmt_role, created_at, updated_at
FROM clusters
WHERE id = $1;

-- name: CreateCluster :one
INSERT INTO clusters (name, instance_name, mysql_port, replication_user, management_user, monitor_user,
                      cred_backend, vault_db_repl_role, vault_db_mgmt_role)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id;

-- name: UpdateCluster :exec
UPDATE clusters
SET instance_name      = $1,
    mysql_port         = $2,
    replication_user   = $3,
    management_user    = $4,
    monitor_user       = $5,
    cred_backend       = $6,
    vault_db_repl_role = $7,
    vault_db_mgmt_role = $8,
    updated_at         = NOW()
WHERE id = $9;

-- name: DeleteCluster :execrows
DELETE FROM clusters WHERE name = $1;

-- name: SetReplicationPassword :exec
UPDATE clusters SET repl_pwd_enc = $1, updated_at = NOW() WHERE id = $2;

-- name: SetManagementPassword :exec
UPDATE clusters SET mgmt_pwd_enc = $1, updated_at = NOW() WHERE id = $2;

-- name: GetEncryptedPasswords :one
SELECT repl_pwd_enc, mgmt_pwd_enc FROM clusters WHERE id = $1;

-- name: SetMonitorPassword :exec
UPDATE clusters SET monitor_pwd_enc = $1, updated_at = NOW() WHERE id = $2;

-- name: GetMonitorPassword :one
SELECT monitor_pwd_enc FROM clusters WHERE id = $1;
