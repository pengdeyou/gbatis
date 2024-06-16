package tests

import (
	"database/sql"
	"time"

	"gitee.com/gobatis/gobatis"
)

// User has one `Account` (has one), many `Pets` (has many) and `Toys` (has many - polymorphic)
// He works in a Company (belongs to), he has a Manager (belongs to - single-table), and also managed a Team (has many - single-table)
// He speaks many languages (many to many) and has many friends (many to many - single-table)
// His pet also has one Toy (has one - polymorphic)
// NamedPet is a reference to a named `Pet` (has one)
type User struct {
	gobatis.Model
	Name      string
	Age       uint
	Birthday  *time.Time
	Account   Account
	Pets      []*Pet
	NamedPet  *Pet
	Toys      []Toy   `gobatis:"polymorphic:Owner"`
	Tools     []Tools `gobatis:"polymorphicType:Type;polymorphicId:CustomID"`
	CompanyID *int
	Company   Company
	ManagerID *uint
	Manager   *User
	Team      []User     `gobatis:"foreignkey:ManagerID"`
	Languages []Language `gobatis:"many2many:UserSpeak;"`
	Friends   []*User    `gobatis:"many2many:user_friends;"`
	Active    bool
}

type Account struct {
	gobatis.Model
	UserID sql.NullInt64
	Number string
}

type Pet struct {
	gobatis.Model
	UserID *uint
	Name   string
	Toy    Toy `gobatis:"polymorphic:Owner;"`
}

type Toy struct {
	gobatis.Model
	Name      string
	OwnerID   string
	OwnerType string
}

type Tools struct {
	gobatis.Model
	Name     string
	CustomID string
	Type     string
}

type Company struct {
	ID   int
	Name string
}

type Language struct {
	Code string `gobatis:"primarykey"`
	Name string
}

type Coupon struct {
	ID               int              `gobatis:"primarykey; size:255"`
	AppliesToProduct []*CouponProduct `gobatis:"foreignKey:CouponId;constraint:OnDelete:CASCADE"`
	AmountOff        uint32           `gobatis:"column:amount_off"`
	PercentOff       float32          `gobatis:"column:percent_off"`
}

type CouponProduct struct {
	CouponId  int    `gobatis:"primarykey;size:255"`
	ProductId string `gobatis:"primarykey;size:255"`
	Desc      string
}

type Order struct {
	gobatis.Model
	Num      string
	Coupon   *Coupon
	CouponID string
}

type Parent struct {
	gobatis.Model
	FavChildID uint
	FavChild   *Child
	Children   []*Child
}

type Child struct {
	gobatis.Model
	Name     string
	ParentID *uint
	Parent   *Parent
}
