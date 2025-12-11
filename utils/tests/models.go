package tests

import (
	"database/sql"
	"time"

	"gitee.com/gbatis/gbatis"
)

// User has one `Account` (has one), many `Pets` (has many) and `Toys` (has many - polymorphic)
// He works in a Company (belongs to), he has a Manager (belongs to - single-table), and also managed a Team (has many - single-table)
// He speaks many languages (many to many) and has many friends (many to many - single-table)
// His pet also has one Toy (has one - polymorphic)
// NamedPet is a reference to a named `Pet` (has one)
type User struct {
	gbatis.Model
	Name      string
	Age       uint
	Birthday  *time.Time
	Account   Account
	Pets      []*Pet
	NamedPet  *Pet
	Toys      []Toy   `gbatis:"polymorphic:Owner"`
	Tools     []Tools `gbatis:"polymorphicType:Type;polymorphicId:CustomID"`
	CompanyID *int
	Company   Company
	ManagerID *uint
	Manager   *User
	Team      []User     `gbatis:"foreignkey:ManagerID"`
	Languages []Language `gbatis:"many2many:UserSpeak;"`
	Friends   []*User    `gbatis:"many2many:user_friends;"`
	Active    bool
}

type Account struct {
	gbatis.Model
	UserID sql.NullInt64
	Number string
}

type Pet struct {
	gbatis.Model
	UserID *uint
	Name   string
	Toy    Toy `gbatis:"polymorphic:Owner;"`
}

type Toy struct {
	gbatis.Model
	Name      string
	OwnerID   string
	OwnerType string
}

type Tools struct {
	gbatis.Model
	Name     string
	CustomID string
	Type     string
}

type Company struct {
	ID   int
	Name string
}

type Language struct {
	Code string `gbatis:"primarykey"`
	Name string
}

type Coupon struct {
	ID               int              `gbatis:"primarykey; size:255"`
	AppliesToProduct []*CouponProduct `gbatis:"foreignKey:CouponId;constraint:OnDelete:CASCADE"`
	AmountOff        uint32           `gbatis:"column:amount_off"`
	PercentOff       float32          `gbatis:"column:percent_off"`
}

type CouponProduct struct {
	CouponId  int    `gbatis:"primarykey;size:255"`
	ProductId string `gbatis:"primarykey;size:255"`
	Desc      string
}

type Order struct {
	gbatis.Model
	Num      string
	Coupon   *Coupon
	CouponID string
}

type Parent struct {
	gbatis.Model
	FavChildID uint
	FavChild   *Child
	Children   []*Child
}

type Child struct {
	gbatis.Model
	Name     string
	ParentID *uint
	Parent   *Parent
}
