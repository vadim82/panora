package catalog

import (
	"context"
	"database/sql"
	"errors"
)

// The experimental provider owns an optional extension table. Older binaries
// can still open the catalog and ignore this data when testing is finished.
func (s *Store) LoadUltrawide(ctx context.Context) ([]byte, error) {
	var exists int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='ultrawide_snapshot'").Scan(&exists); err != nil || exists == 0 {
		return nil, err
	}
	var data []byte
	err := s.db.QueryRowContext(ctx, "SELECT data FROM ultrawide_snapshot WHERE id=1").Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return data, err
}

func (s *Store) SaveUltrawide(ctx context.Context, data []byte) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS ultrawide_snapshot(id INTEGER PRIMARY KEY CHECK(id=1),data BLOB NOT NULL)"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO ultrawide_snapshot(id,data) VALUES(1,?)", data); err != nil {
		return err
	}
	return tx.Commit()
}
