package tg

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func tableColumns(ctx context.Context, tx *sql.Tx, schema, table string) (map[string]bool, []string, error) {
	rows, err := tx.QueryContext(ctx, fmt.Sprintf("PRAGMA %s.table_info(%s)", schema, table))
	if err != nil {
		return nil, nil, fmt.Errorf("tg.tableColumns(%s.%s): %w", schema, table, err)
	}
	defer func() { _ = rows.Close() }()

	cols := make(map[string]bool)
	var ordered []string
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return nil, nil, fmt.Errorf("tg.tableColumns(%s.%s) scan: %w", schema, table, err)
		}
		cols[name] = true
		ordered = append(ordered, name)
	}
	return cols, ordered, rows.Err()
}

// copyTableByCommonColumns copies rows from src.<table> to main.<table> matching
// strictly by column name so upgraded PC schemas and fresh Phone schemas never shift columns.
func copyTableByCommonColumns(ctx context.Context, tx *sql.Tx, table string) error {
	mainSet, mainCols, err := tableColumns(ctx, tx, "main", table)
	if err != nil {
		return err
	}
	srcSet, _, err := tableColumns(ctx, tx, "src", table)
	if err != nil {
		return err
	}
	var common []string
	for _, c := range mainCols {
		if mainSet[c] && srcSet[c] {
			common = append(common, c)
		}
	}
	if len(common) == 0 {
		return fmt.Errorf("tg.copyTableByCommonColumns(%s): no common columns", table)
	}
	colList := strings.Join(common, ", ")
	q := fmt.Sprintf("INSERT OR REPLACE INTO %s (%s) SELECT %s FROM src.%s", table, colList, colList, table)
	if _, err := tx.ExecContext(ctx, q); err != nil {
		return fmt.Errorf("tg.copyTableByCommonColumns(%s): %w", table, err)
	}
	return nil
}
