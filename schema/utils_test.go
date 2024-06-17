package schema

import (
	"reflect"
	"testing"
)

func TestRemoveSettingFromTag(t *testing.T) {
	tags := map[string]string{
		`gobatis:"before:value;column:db;after:value" other:"before:value;column:db;after:value"`:  `gobatis:"before:value;after:value" other:"before:value;column:db;after:value"`,
		`gobatis:"before:value;column:db;" other:"before:value;column:db;after:value"`:             `gobatis:"before:value;" other:"before:value;column:db;after:value"`,
		`gobatis:"before:value;column:db" other:"before:value;column:db;after:value"`:              `gobatis:"before:value;" other:"before:value;column:db;after:value"`,
		`gobatis:"column:db" other:"before:value;column:db;after:value"`:                           `gobatis:"" other:"before:value;column:db;after:value"`,
		`gobatis:"before:value;column:db ;after:value" other:"before:value;column:db;after:value"`: `gobatis:"before:value;after:value" other:"before:value;column:db;after:value"`,
		`gobatis:"before:value;column:db; after:value" other:"before:value;column:db;after:value"`: `gobatis:"before:value; after:value" other:"before:value;column:db;after:value"`,
		`gobatis:"before:value;column; after:value" other:"before:value;column:db;after:value"`:    `gobatis:"before:value; after:value" other:"before:value;column:db;after:value"`,
	}

	for k, v := range tags {
		if string(removeSettingFromTag(reflect.StructTag(k), "column")) != v {
			t.Errorf("%v after removeSettingFromTag should equal %v, but got %v", k, v, removeSettingFromTag(reflect.StructTag(k), "column"))
		}
	}
}
