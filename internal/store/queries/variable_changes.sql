-- name: InsertVariableChange :exec
INSERT INTO variable_changes
    (cluster_name, node_hostname, variable_name, old_value, new_value, changed_by, changed_at)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: ListVariableChanges :many
SELECT id, cluster_name, node_hostname, variable_name, old_value, new_value, changed_by, changed_at
FROM variable_changes
WHERE cluster_name = $1 AND node_hostname = $2
ORDER BY changed_at DESC
LIMIT $3;
