package schema_test

import (
	"database/sql"
	"time"

	"gitee.com/gobatis/gobatis"
	"gitee.com/gobatis/gobatis/utils/tests"
)

type User struct {
	*gobatis.Model
	Name      *string
	Age       *uint
	Birthday  *time.Time
	Account   *tests.Account
	Pets      []*tests.Pet
	Toys      []*tests.Toy `gobatis:"polymorphic:Owner"`
	CompanyID *int
	Company   *tests.Company
	ManagerID *uint
	Manager   *User
	Team      []*User           `gobatis:"foreignkey:ManagerID"`
	Languages []*tests.Language `gobatis:"many2many:UserSpeak"`
	Friends   []*User           `gobatis:"many2many:user_friends"`
	Active    *bool
}

type (
	mytime time.Time
	myint  int
	mybool = bool
)

type AdvancedDataTypeUser struct {
	ID           sql.NullInt64
	Name         *sql.NullString
	Birthday     sql.NullTime
	RegisteredAt mytime
	DeletedAt    *mytime
	Active       mybool
	Admin        *mybool
}

type BaseModel struct {
	ID        uint
	CreatedAt time.Time
	CreatedBy *int
	Created   *VersionUser `gobatis:"foreignKey:CreatedBy"`
	UpdatedAt time.Time
	DeletedAt gobatis.DeletedAt `gobatis:"index"`
}

type VersionModel struct {
	BaseModel
	Version int
}

type VersionUser struct {
	VersionModel
	Name     string
	Age      uint
	Birthday *time.Time
}
