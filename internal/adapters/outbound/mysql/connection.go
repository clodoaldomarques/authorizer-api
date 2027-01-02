package mysql

import (
	"database/sql"
	"time"

	"github.com/clodoaldomarques/authorizer-api/config"
	_ "github.com/go-sql-driver/mysql"
)

// Open opens the configured MySQL database and sets pool limits.
func Open(cfg *config.Config) (*sql.DB, error) {
	db, err := sql.Open("mysql", cfg.GetMySQLConnectionString())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)
	return db, nil
}
