package schema_test

import (
	"database/sql"
	"time"

	"gitee.com/gbatis/gbatis"
	"gitee.com/gbatis/gbatis/utils/tests"
)

type User struct {
	*gbatis.Model
	Name      *string
	Age       *uint
	Birthday  *time.Time
	Account   *tests.Account
	Pets      []*tests.Pet
	Toys      []*tests.Toy `gbatis:"polymorphic:Owner"`
	CompanyID *int
	Company   *tests.Company
	ManagerID *uint
	Manager   *User
	Team      []*User           `gbatis:"foreignkey:ManagerID"`
	Languages []*tests.Language `gbatis:"many2many:UserSpeak"`
	Friends   []*User           `gbatis:"many2many:user_friends"`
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
	Created   *VersionUser `gbatis:"foreignKey:CreatedBy"`
	UpdatedAt time.Time
	DeletedAt gbatis.DeletedAt `gbatis:"index"`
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
