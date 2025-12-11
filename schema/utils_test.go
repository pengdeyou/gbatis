package schema

import (
	"reflect"
	"testing"
)

func TestRemoveSettingFromTag(t *testing.T) {
	tags := map[string]string{
		`gbatis:"before:value;column:db;after:value" other:"before:value;column:db;after:value"`:  `gbatis:"before:value;after:value" other:"before:value;column:db;after:value"`,
		`gbatis:"before:value;column:db;" other:"before:value;column:db;after:value"`:             `gbatis:"before:value;" other:"before:value;column:db;after:value"`,
		`gbatis:"before:value;column:db" other:"before:value;column:db;after:value"`:              `gbatis:"before:value;" other:"before:value;column:db;after:value"`,
		`gbatis:"column:db" other:"before:value;column:db;after:value"`:                           `gbatis:"" other:"before:value;column:db;after:value"`,
		`gbatis:"before:value;column:db ;after:value" other:"before:value;column:db;after:value"`: `gbatis:"before:value;after:value" other:"before:value;column:db;after:value"`,
		`gbatis:"before:value;column:db; after:value" other:"before:value;column:db;after:value"`: `gbatis:"before:value; after:value" other:"before:value;column:db;after:value"`,
		`gbatis:"before:value;column; after:value" other:"before:value;column:db;after:value"`:    `gbatis:"before:value; after:value" other:"before:value;column:db;after:value"`,
	}

	for k, v := range tags {
		if string(removeSettingFromTag(reflect.StructTag(k), "column")) != v {
			t.Errorf("%v after removeSettingFromTag should equal %v, but got %v", k, v, removeSettingFromTag(reflect.StructTag(k), "column"))
		}
	}
}
