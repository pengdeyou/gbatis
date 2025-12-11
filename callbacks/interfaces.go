package callbacks

import "gitee.com/gbatis/gbatis"

type BeforeCreateInterface interface {
	BeforeCreate(*gbatis.DB) error
}

type AfterCreateInterface interface {
	AfterCreate(*gbatis.DB) error
}

type BeforeUpdateInterface interface {
	BeforeUpdate(*gbatis.DB) error
}

type AfterUpdateInterface interface {
	AfterUpdate(*gbatis.DB) error
}

type BeforeSaveInterface interface {
	BeforeSave(*gbatis.DB) error
}

type AfterSaveInterface interface {
	AfterSave(*gbatis.DB) error
}

type BeforeDeleteInterface interface {
	BeforeDelete(*gbatis.DB) error
}

type AfterDeleteInterface interface {
	AfterDelete(*gbatis.DB) error
}

type AfterFindInterface interface {
	AfterFind(*gbatis.DB) error
}
