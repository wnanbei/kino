//go:build !android

package store

import (
	"context"

	"github.com/egoist/mygo/plugins/sqlite"
)

type mygoSQLiteDriver struct {
	db *sqlite.DB
}

func openSQLDriver(ctx context.Context, dbPath string) (sqlDriver, error) {
	db, err := sqlite.Open(ctx, dbPath, sqlite.OpenOptions{})
	if err != nil {
		return nil, err
	}
	return &mygoSQLiteDriver{db: db}, nil
}

func sqliteNativeAvailable() error {
	return sqlite.Load()
}

func (d *mygoSQLiteDriver) Execute(ctx context.Context, sql string, args ...any) error {
	_, err := d.db.Execute(ctx, sql, args...)
	return err
}

func (d *mygoSQLiteDriver) Query(ctx context.Context, sql string, args ...any) ([][]any, error) {
	rows, err := d.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return rows.Values, nil
}

func (d *mygoSQLiteDriver) Transaction(ctx context.Context, stmts []sqlStatement) error {
	tx := make([]sqlite.Statement, len(stmts))
	for i, s := range stmts {
		tx[i] = sqlite.Statement{
			SQL:  s.SQL,
			Args: s.Args,
		}
	}
	_, err := d.db.Transaction(ctx, tx)
	return err
}

func (d *mygoSQLiteDriver) Close() error {
	return d.db.Close()
}
