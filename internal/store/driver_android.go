//go:build android

package store

import (
	"context"

	"github.com/wnanbei/kino/plugins/androidstore"
)

type androidDriver struct {
	id int64
}

func openSQLDriver(ctx context.Context, dbPath string) (sqlDriver, error) {
	id, err := androidstore.Open(ctx, dbPath)
	if err != nil {
		return nil, err
	}
	return &androidDriver{id: id}, nil
}

func sqliteNativeAvailable() error {
	return nil
}

func (d *androidDriver) Execute(ctx context.Context, sql string, args ...any) error {
	return androidstore.Execute(ctx, d.id, sql, args)
}

func (d *androidDriver) Query(ctx context.Context, sql string, args ...any) ([][]any, error) {
	return androidstore.Query(ctx, d.id, sql, args)
}

func (d *androidDriver) Transaction(ctx context.Context, stmts []sqlStatement) error {
	nativeStmts := make([]androidstore.Statement, len(stmts))
	for i, s := range stmts {
		nativeStmts[i] = androidstore.Statement{
			SQL:  s.SQL,
			Args: s.Args,
		}
	}
	return androidstore.Transaction(ctx, d.id, nativeStmts)
}

func (d *androidDriver) Close() error {
	return androidstore.Close(context.Background(), d.id)
}
