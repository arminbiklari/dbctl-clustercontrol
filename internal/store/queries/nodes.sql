-- name: ListNodes :many
SELECT id, cluster_id, hostname, host, port, ssh_port,
       proxysql_reader_weight, is_backup_node, is_data_node, created_at, updated_at
FROM cluster_nodes
WHERE cluster_id = $1
ORDER BY proxysql_reader_weight, hostname;

-- name: GetNodeByID :one
SELECT id, cluster_id, hostname, host, port, ssh_port,
       proxysql_reader_weight, is_backup_node, is_data_node, created_at, updated_at
FROM cluster_nodes
WHERE id = $1;

-- name: GetNodeByHostname :one
SELECT id, cluster_id, hostname, host, port, ssh_port,
       proxysql_reader_weight, is_backup_node, is_data_node, created_at, updated_at
FROM cluster_nodes
WHERE cluster_id = $1 AND hostname = $2;

-- name: AddNode :one
INSERT INTO cluster_nodes
    (cluster_id, hostname, host, port, ssh_port, proxysql_reader_weight, is_backup_node, is_data_node)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id;

-- name: UpdateNode :execrows
UPDATE cluster_nodes
SET host                  = $1,
    port                  = $2,
    ssh_port              = $3,
    proxysql_reader_weight = $4,
    is_backup_node        = $5,
    is_data_node          = $6,
    updated_at            = NOW()
WHERE cluster_id = $7 AND hostname = $8;

-- name: DeleteNode :execrows
DELETE FROM cluster_nodes WHERE cluster_id = $1 AND hostname = $2;
