package androidstore

import (
	"context"

	"github.com/egoist/mygo"
)

const pluginID = "androidstore"

// Statement is a parameterized SQL statement executed inside a transaction.
type Statement struct {
	SQL  string `json:"sql"`
	Args []any  `json:"args"`
}

// Open opens or creates an Android SQLite database at path (or ":memory:").
func Open(ctx context.Context, path string) (int64, error) {
	var out struct {
		ID int64 `json:"id"`
	}
	err := mygo.Native(pluginID).Call(ctx, "open", map[string]any{
		"path": path,
	}, &out)
	return out.ID, err
}

// Execute runs a single parameterized SQL statement.
func Execute(ctx context.Context, dbID int64, sql string, args []any) error {
	if args == nil {
		args = []any{}
	}
	return mygo.Native(pluginID).Call(ctx, "execute", map[string]any{
		"id":   dbID,
		"sql":  sql,
		"args": args,
	}, nil)
}

// Query executes a single SQL query and returns decoded rows.
func Query(ctx context.Context, dbID int64, sql string, args []any) ([][]any, error) {
	if args == nil {
		args = []any{}
	}
	var out struct {
		Rows [][]any `json:"rows"`
	}
	err := mygo.Native(pluginID).Call(ctx, "query", map[string]any{
		"id":   dbID,
		"sql":  sql,
		"args": args,
	}, &out)
	return out.Rows, err
}

// Transaction executes all statements atomically inside a single SQLite transaction.
func Transaction(ctx context.Context, dbID int64, stmts []Statement) error {
	if stmts == nil {
		stmts = []Statement{}
	}
	return mygo.Native(pluginID).Call(ctx, "transaction", map[string]any{
		"id":         dbID,
		"statements": stmts,
	}, nil)
}

// Close closes an open Android SQLite database handle.
func Close(ctx context.Context, dbID int64) error {
	return mygo.Native(pluginID).Call(ctx, "close", map[string]any{
		"id": dbID,
	}, nil)
}
