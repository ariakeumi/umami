package main

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/crypto/bcrypt"
)

//go:embed sqlite.sql
var sqliteSchema string

type database struct {
	*sql.DB
	sqlite     bool
	overview   bool
	integerIDs bool
	compact    bool
	cache      reportCache
}

func openDatabase(ctx context.Context, dsn, password string) (*database, error) {
	var db *sql.DB
	var err error
	local := strings.HasPrefix(dsn, "sqlite:") || strings.HasPrefix(dsn, "file:")
	if local {
		path := strings.TrimPrefix(dsn, "sqlite:")
		path = strings.TrimPrefix(path, "//")
		path = strings.TrimPrefix(path, "file:")
		if path == "" || strings.ContainsAny(path, "?#") {
			return nil, errors.New("expected SQLite file path without query parameters")
		}
		db, err = sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_txlock=immediate")
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(1)
	} else {
		cfg, e := pgx.ParseConfig(dsn)
		if e != nil {
			return nil, errors.New("invalid DATABASE_URL")
		}
		cfg.RuntimeParams["timezone"] = "UTC"
		cfg.RuntimeParams["statement_timeout"] = "12000"
		db = stdlib.OpenDB(*cfg)
		db.SetMaxOpenConns(6)
	}
	if err = db.PingContext(ctx); err == nil && local {
		err = initSQLite(ctx, db, password)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	d := &database{DB: db, sqlite: local}
	if local {
		if err = db.QueryRowContext(ctx, "select user_version in (2,3),user_version=3, exists(select 1 from sqlite_master where name='lite_revision') from pragma_user_version").Scan(&d.integerIDs, &d.compact, &d.overview); err != nil {
			db.Close()
			return nil, err
		}
	}
	return d, nil
}

func initSQLite(ctx context.Context, db *sql.DB, password string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version, tables int
	if err = tx.QueryRowContext(ctx, "pragma user_version").Scan(&version); err != nil {
		return err
	}
	if version == 1 || version == 2 || version == 3 {
		return nil
	}
	if err = tx.QueryRowContext(ctx, "select count(*) from sqlite_master where type='table'").Scan(&tables); err != nil {
		return err
	}
	if version != 0 || tables != 0 {
		return errors.New("expected an empty SQLite file or a supported Lite database")
	}
	if utf8.RuneCountInString(password) < 10 || len(password) > 72 {
		return errors.New("set SQLITE_ADMIN_PASSWORD (at least 10 characters, at most 72 bytes) for first startup")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, sqliteSchema); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `insert into "user"(user_id,username,password,role) values($1,'admin',$2,'admin')`, uuid.NewString(), string(hash)); err != nil {
		return err
	}
	return tx.Commit()
}

const sqliteTime = "2006-01-02T15:04:05.000Z"

func (db *database) timestamp(t time.Time) any {
	if db.compact {
		return t.UnixMilli()
	}
	if db.sqlite {
		return t.UTC().Format(sqliteTime)
	}
	return t
}

// Only translate function names in static JSON projections.
func (db *database) jsonSQL(query string) string {
	if db.sqlite {
		return strings.NewReplacer("json_build_object(", "json_object(", "json_agg(", "json_group_array(", "json_object_agg(", "json_group_object(").Replace(query)
	}
	return query
}

func (db *database) query(postgres, local string) string {
	if db.sqlite {
		return local
	}
	return postgres
}
