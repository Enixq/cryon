//go:build android

package sqlite

import (
	"database/sql"
	"github.com/mattn/go-sqlite3"
	"strings"
)

func init() {
	sql.Register("cryon_sqlite3", &sqlite3.SQLiteDriver{ConnectHook: func(c *sqlite3.SQLiteConn) error {
		return c.RegisterFunc("cryon_lower", strings.ToLower, true)
	}})
}

const sqliteDriverName = "cryon_sqlite3"
