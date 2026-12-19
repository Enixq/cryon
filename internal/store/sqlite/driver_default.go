//go:build !android

package sqlite

import (
	"database/sql/driver"
	"fmt"
	"modernc.org/sqlite"
	"strings"
)

func init() {
	if err := sqlite.RegisterDeterministicScalarFunction("cryon_lower", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if args[0] == nil {
			return "", nil
		}
		return strings.ToLower(fmt.Sprint(args[0])), nil
	}); err != nil {
		panic(err)
	}
}

const sqliteDriverName = "sqlite"
