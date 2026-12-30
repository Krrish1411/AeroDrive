package vfs

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// NodeProp represents a single namespaced key/value metadata entry attached to a node.
type NodeProp struct {
	NodeID    string
	Namespace string
	Key       string
	ValueJSON string
	CreatedAt int64
	UpdatedAt int64
}

// SetNodeProp inserts or updates a metadata property for a node.
func SetNodeProp(ctx context.Context, db *sql.DB, nodeID, namespace, key, valueJSON string) error {
	if valueJSON == "" {
		valueJSON = "{}"
	}
	now := time.Now().Unix()
	const q = `
INSERT INTO node_props (node_id, namespace, key, value_json, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(node_id, namespace, key) DO UPDATE SET
    value_json = excluded.value_json,
    updated_at = excluded.updated_at`
	if _, err := db.ExecContext(ctx, q, nodeID, namespace, key, valueJSON, now, now); err != nil {
		return fmt.Errorf("vfs.setNodeProp: %w", err)
	}
	return nil
}

// GetNodeProps returns properties for nodeID. If namespace is empty, all namespaces are returned.
func GetNodeProps(ctx context.Context, db *sql.DB, nodeID, namespace string) ([]NodeProp, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if namespace == "" {
		rows, err = db.QueryContext(ctx, `
SELECT node_id, namespace, key, value_json, created_at, updated_at
FROM node_props
WHERE node_id = ?
ORDER BY namespace, key`, nodeID)
	} else {
		rows, err = db.QueryContext(ctx, `
SELECT node_id, namespace, key, value_json, created_at, updated_at
FROM node_props
WHERE node_id = ? AND namespace = ?
ORDER BY namespace, key`, nodeID, namespace)
	}
	if err != nil {
		return nil, fmt.Errorf("vfs.getNodeProps: %w", err)
	}
	defer rows.Close()

	var out []NodeProp
	for rows.Next() {
		var p NodeProp
		if err := rows.Scan(&p.NodeID, &p.Namespace, &p.Key, &p.ValueJSON, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, fmt.Errorf("vfs.getNodeProps: scan: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("vfs.getNodeProps: rows: %w", err)
	}
	return out, nil
}

// DeleteNodeProp removes a single metadata property from a node.
func DeleteNodeProp(ctx context.Context, db *sql.DB, nodeID, namespace, key string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM node_props WHERE node_id = ? AND namespace = ? AND key = ?`, nodeID, namespace, key); err != nil {
		return fmt.Errorf("vfs.deleteNodeProp: %w", err)
	}
	return nil
}

// ListNodeIDsByProp returns all node IDs matching the given (namespace, key) pair.
func ListNodeIDsByProp(ctx context.Context, db *sql.DB, namespace, key string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT node_id FROM node_props WHERE namespace = ? AND key = ? ORDER BY node_id`, namespace, key)
	if err != nil {
		return nil, fmt.Errorf("vfs.listNodeIDsByProp: %w", err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("vfs.listNodeIDsByProp: scan: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("vfs.listNodeIDsByProp: rows: %w", err)
	}
	return ids, nil
}
