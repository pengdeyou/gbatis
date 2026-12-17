package gbatis

import (
	"fmt"
	"reflect"
	"strings"
)

// RelationKind 描述关联类型。
type RelationKind string

const (
	// HasMany 一对多：外键在目标表（用户 → 订单）
	HasMany RelationKind = "hasMany"
	// HasOne 一对一：外键在目标表（用户 → 资料）
	HasOne RelationKind = "hasOne"
	// BelongsTo 多对一：外键在当前表（订单 → 用户）
	BelongsTo RelationKind = "belongsTo"
	// ManyToMany 多对多：通过中间表关联（用户 ↔ 角色）
	ManyToMany RelationKind = "manyToMany"
)

// Relation 描述实体之间的关联关系。
type Relation struct {
	// FieldName 关联字段在当前实体中的 Go 字段名。
	FieldName string
	// Kind 关联类型。
	Kind RelationKind
	// ForeignKey 外键列名（hasMany/hasOne 在目标表，belongsTo 在当前表）。
	ForeignKey string
	// TargetKey 目标表主键列名，默认取目标实体主键。
	TargetKey string
	// JoinTable 多对多的中间表名。
	JoinTable string
	// JoinForeignKey 中间表中指向当前实体的列名。
	JoinForeignKey string
	// JoinTargetKey 中间表中指向目标实体的列名。
	JoinTargetKey string
	// Target 目标实体类型。
	Target reflect.Type
	// TargetField 关联字段在目标实体中对应的 Go 字段名（用于反查）。
	TargetField string
}

// IsSlice 是否是切片类型（一对多 / 多对多）。
func (r *Relation) IsSlice() bool {
	return r.Target != nil && r.Target.Kind() == reflect.Slice
}

// TargetElem 返回切片元素类型，非切片则返回自身（指针会被解引用）。
func (r *Relation) TargetElem() reflect.Type {
	if r == nil || r.Target == nil {
		return nil
	}
	t := r.Target
	if t.Kind() == reflect.Slice {
		t = t.Elem()
	}
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	return t
}

// Relation 按字段名查找关联定义。
func (m *ModelMeta) Relation(fieldName string) *Relation {
	for i := range m.Relations {
		if m.Relations[i].FieldName == fieldName {
			return &m.Relations[i]
		}
	}
	return nil
}

// isRelationField 判断字段名是否为关联字段。
func (m *ModelMeta) isRelationField(name string) bool {
	for i := range m.Relations {
		if m.Relations[i].FieldName == name {
			return true
		}
	}
	return false
}

// resolveRelations 解析实体中的关联字段。
func resolveRelations(t reflect.Type, meta *ModelMeta) error {
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if sf.PkgPath != "" && !sf.Anonymous {
			continue
		}
		tag := sf.Tag.Get("gbatis")
		if tag == "" || tag == "-" {
			continue
		}
		opts := parseTag(tag)
		flags := tagFlags(opts)

		// 显式声明关联类型
		kindStr := opts["relation"]
		hasFK := opts["foreignKey"] != ""

		// 兼容旧版写法：只写 foreignKey，按字段类型推导关联类型
		if kindStr == "" && !hasFK {
			continue
		}

		rel := &Relation{FieldName: sf.Name}

		if kindStr != "" {
			// 关联类型大小写不敏感，归一化到标准常量
			switch strings.ToLower(kindStr) {
			case "hasmany":
				rel.Kind = HasMany
			case "hasone":
				rel.Kind = HasOne
			case "belongsto":
				rel.Kind = BelongsTo
			case "manytomany":
				rel.Kind = ManyToMany
			default:
				return fmt.Errorf("gbatis: 实体 %s 的字段 %s 关联类型非法: %s", t.Name(), sf.Name, kindStr)
			}
		} else {
			// 旧版 foreignKey 写法：切片 → 一对多，指针 → 一对一，值类型 → 多对一
			rel.Kind = BelongsTo
			for _, f := range flags {
				if f == "hasMany" {
					rel.Kind = HasMany
				}
			}
			ft := sf.Type
			if ft.Kind() == reflect.Slice {
				rel.Kind = HasMany
			} else if ft.Kind() == reflect.Ptr {
				rel.Kind = HasOne
			}
		}

		// 目标类型：切片取元素类型
		ft := sf.Type
		if ft.Kind() == reflect.Slice {
			rel.Target = ft
		} else {
			rel.Target = ft
		}
		elem := rel.TargetElem()
		if elem == nil || elem.Kind() != reflect.Struct {
			return fmt.Errorf("gbatis: 实体 %s 的关联字段 %s 目标类型非法: %s", t.Name(), sf.Name, sf.Type)
		}
		rel.TargetField = sf.Name

		rel.ForeignKey = opts["foreignKey"]
		rel.TargetKey = opts["targetKey"]
		rel.JoinTable = opts["joinTable"]
		rel.JoinForeignKey = opts["joinForeignKey"]
		rel.JoinTargetKey = opts["joinTargetKey"]

		meta.Relations = append(meta.Relations, *rel)
	}
	return nil
}

// resolveRelationKeys 解析关联中的外键与目标键列名。
// foreignKey 可以写列名（user_id）或 Go 字段名（UserID），两种都能识别。
func resolveRelationKeys(rel *Relation, owner *ModelMeta, target *ModelMeta) error {
	// 目标键：默认取目标实体主键
	if rel.TargetKey == "" {
		if len(target.PrimaryKeys) == 0 {
			return fmt.Errorf("gbatis: 关联目标 %s 没有主键，无法确定 targetKey", target.Type.Name())
		}
		rel.TargetKey = target.PrimaryKeys[0].Column
	}

	// 外键
	if rel.ForeignKey == "" {
		return fmt.Errorf("gbatis: 关联 %s.%s 未指定 foreignKey", owner.Type.Name(), rel.FieldName)
	}
	rel.ForeignKey = resolveColumnName(owner, target, rel.ForeignKey, rel.Kind)
	return nil
}

// resolveColumnName 把外键写法解析为真实列名。
//
//	hasMany / hasOne → 外键在目标表
//	belongsTo       → 外键在当前表
func resolveColumnName(owner, target *ModelMeta, raw string, kind RelationKind) string {
	// 先按列名精确匹配
	if kind == BelongsTo {
		if f := owner.Field(raw); f != nil {
			return f.Column
		}
	} else {
		if f := target.Field(raw); f != nil {
			return f.Column
		}
	}
	// 再按 Go 字段名匹配
	if kind == BelongsTo {
		if f := owner.FieldByName(raw); f != nil {
			return f.Column
		}
	} else {
		if f := target.FieldByName(raw); f != nil {
			return f.Column
		}
	}
	// 已经是合法列名则原样使用
	return raw
}
