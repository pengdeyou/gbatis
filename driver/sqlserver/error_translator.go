package sqlserver

import (
	"github.com/microsoft/go-mssqldb"

	"gitee.com/gbatis/gbatis"
)

// The error codes to map mssql errors to gbatis errors, here is a reference about error codes for mssql https://learn.microsoft.com/en-us/sql/relational-databases/errors-events/database-engine-events-and-errors?view=sql-server-ver16
var errCodes = map[int32]error{
	2627: gbatis.ErrDuplicatedKey,
	547:  gbatis.ErrForeignKeyViolated,
}

type ErrMessage struct {
	Number  int32  `json:"Number"`
	Message string `json:"Message"`
}

// Translate it will translate the error to native gbatis errors.
func (dialector Dialector) Translate(err error) error {
	if mssqlErr, ok := err.(mssql.Error); ok {
		if translatedErr, found := errCodes[mssqlErr.Number]; found {
			return translatedErr
		}
		return err
	}

	return err
}
