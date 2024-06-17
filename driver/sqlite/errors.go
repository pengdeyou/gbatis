package sqlite

import "errors"

var (
	ErrConstraintsNotImplemented = errors.New("constraints not implemented on sqlite, consider using DisableForeignKeyConstraintWhenMigrating, more details https://github.com/go-gobatis/gobatis/wiki/GOBATIS-V2-Release-Note-Draft#all-new-migrator")
)
