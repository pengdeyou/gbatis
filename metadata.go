package gbatis

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"
)

// FieldMeta 描述实体中一个字段与数据库列的映射关系。
type FieldMeta struct {
	Name           string // Go 字段名
	Column         string // 数据库列名
	FieldIndex     int    // 字段在结构体中的顺序
	GoType         reflect.Type
	Nullable       bool
	PrimaryKey     bool
	AutoIncrement  bool
	AutoCreateTime bool
	AutoUpdateTime bool
	SoftDelete     bool
	Size           int
	HasSize        bool
	Default        string
	HasDefault     bool
	UniqueIndex    bool
	HasIndex       bool
	Unique         bool
	Version        bool        // 乐观锁字段（对应 Java @Version）
	Snowflake      bool        // 主键由雪花算法生成
	Transient      bool        // 不参与映射（对应 Java @Transient）
	TypeHandler    TypeHandler // 自定义类型转换器（对应 Java @TypeHandler）
	Comment        string
	Tags           []string
}

// ModelMeta 描述一个实体的完整元数据。
type ModelMeta struct {
	Type               reflect.Type
	Table              string
	Fields             []*FieldMeta
	byColumn           map[string]*FieldMeta
	byName             map[string]*FieldMeta
	PrimaryKeys        []*FieldMeta
	Relations          []Relation
	HasAutoCreateTime  bool
	HasAutoUpdateTime  bool
	HasSoftDelete      bool
	unresolvedHandlers []string
}

// Field 按列名查找字段元数据。
func (m *ModelMeta) Field(column string) *FieldMeta {
	if f, ok := m.byColumn[strings.ToLower(column)]; ok {
		return f
	}
	return nil
}

// FieldByName 按 Go 字段名查找字段元数据。
func (m *ModelMeta) FieldByName(name string) *FieldMeta {
	return m.byName[name]
}

// ColumnOf 返回 Go 字段名对应的列名，未找到时返回原值。
func (m *ModelMeta) ColumnOf(fieldName string) string {
	if f, ok := m.byName[fieldName]; ok {
		return f.Column
	}
	return fieldName
}

var metaRegistry sync.Map // reflect.Type -> *ModelMeta

// MetaOf 返回实体类型的元数据，首次调用时解析并缓存。
func MetaOf(model any) (*ModelMeta, error) {
	t := reflect.TypeOf(model)
	for t != nil && t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("gbatis: %T 不是结构体类型，无法解析实体元数据", model)
	}
	if v, ok := metaRegistry.Load(t); ok {
		return v.(*ModelMeta), nil
	}
	meta, err := parseModel(t, model)
	if err != nil {
		return nil, err
	}
	if len(meta.unresolvedHandlers) > 0 {
		return nil, fmt.Errorf("gbatis: 实体 %s 引用了未注册的 typeHandler: %s",
			t.Name(), strings.Join(meta.unresolvedHandlers, ", "))
	}
	actual, _ := metaRegistry.LoadOrStore(t, meta)
	return actual.(*ModelMeta), nil
}

func parseModel(t reflect.Type, model any) (*ModelMeta, error) {
	meta := &ModelMeta{
		Type:     t,
		byColumn: map[string]*FieldMeta{},
		byName:   map[string]*FieldMeta{},
	}

	// 表名解析：显式注册 > TableName() 接口 > 默认推导
	if v, ok := tableRegistry.Load(t); ok {
		meta.Table = v.(string)
	} else if model != nil {
		if tn, ok := model.(TableNamer); ok && tn.TableName() != "" {
			meta.Table = tn.TableName()
		}
	}

	// 先解析关联，关联字段不参与列映射
	if err := resolveRelations(t, meta); err != nil {
		return nil, err
	}
	collectFields(t, meta)

	if meta.Table == "" {
		meta.Table = DefaultTableName(t.Name())
	}
	if len(meta.Fields) == 0 {
		return nil, fmt.Errorf("gbatis: 实体 %s 没有可映射的字段", t.Name())
	}
	return meta, nil
}

// collectFields 递归收集字段，支持匿名嵌入结构体（Embedded）。
func collectFields(t reflect.Type, meta *ModelMeta) {
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if sf.PkgPath != "" && !sf.Anonymous { // 非导出字段
			continue
		}
		if sf.Anonymous {
			ft := sf.Type
			for ft.Kind() == reflect.Ptr {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct && sf.Tag.Get("gbatis") == "" {
				collectFields(ft, meta)
				continue
			}
		}
		if sf.Tag.Get("gbatis") == "-" {
			continue
		}
		if meta.isRelationField(sf.Name) {
			continue // 关联字段不映射为列
		}

		opts := parseTag(sf.Tag.Get("gbatis"))
		f := &FieldMeta{
			Name:       sf.Name,
			Column:     defaultColumnName(sf.Name),
			FieldIndex: i,
			GoType:     sf.Type,
		} // 列名以 Java 生态的标准写法 column 为准，field 作为旧版 gbatis 的兼容别名。
		if v, ok := opts["column"]; ok && v != "" {
			f.Column = v
		} else if v, ok := opts["field"]; ok && v != "" {
			f.Column = v
		}
		for _, key := range tagFlags(opts) {
			f.Tags = append(f.Tags, key)
			switch key {
			case "primaryKey", "primary_key", "pk", "id": // @TableId / @Id
				f.PrimaryKey = true
			case "autoIncrement", "auto_increment", "autoIncrementKey", "generated", "generatedValue": // @GeneratedValue
				f.AutoIncrement = true
			case "autoCreateTime", "auto_create_time": // @CreatedDate
				f.AutoCreateTime = true
			case "autoUpdateTime", "auto_update_time": // @LastModifiedDate
				f.AutoUpdateTime = true
			case "softDelete", "soft_delete", "logicDelete": // @LogicDelete
				f.SoftDelete = true
			case "version": // @Version 乐观锁
				f.Version = true
			case "snowflake", "snowFlake", "snowflakeId": // 雪花 ID 主键
				f.Snowflake = true
				f.PrimaryKey = true
			case "notNull", "not_null": // @NotNull
				f.Nullable = false
			case "null", "nullable":
				f.Nullable = true
			case "uniqueIndex", "unique_index": // @TableIndex(unique)
				f.UniqueIndex = true
			case "index": // @TableIndex
				f.HasIndex = true
			case "unique":
				f.Unique = true
			case "transient", "ignore": // @Transient
				f.Transient = true
			}
		}
		if v, ok := opts["size"]; ok {
			if n, err := parseInt(v); err == nil {
				f.Size, f.HasSize = n, true
			}
		}
		if v, ok := opts["default"]; ok {
			f.Default, f.HasDefault = v, true
		}
		if v, ok := opts["comment"]; ok {
			f.Comment = v
		}
		if name, ok := opts["typeHandler"]; ok && name != "" {
			h, found := GetTypeHandler(name)
			if !found {
				// 未注册的转换器：记录下来，在 MetaOf 阶段统一报错
				meta.unresolvedHandlers = append(meta.unresolvedHandlers,
					fmt.Sprintf("%s.%s: %s", t.Name(), sf.Name, name))
			}
			f.TypeHandler = h
		}

		if f.Transient {
			continue // @Transient 字段不参与映射
		}
		meta.Fields = append(meta.Fields, f)
		meta.byColumn[strings.ToLower(f.Column)] = f
		meta.byName[f.Name] = f
		if f.PrimaryKey {
			meta.PrimaryKeys = append(meta.PrimaryKeys, f)
		}
		if f.AutoCreateTime {
			meta.HasAutoCreateTime = true
		}
		if f.AutoUpdateTime {
			meta.HasAutoUpdateTime = true
		}
		if f.SoftDelete {
			meta.HasSoftDelete = true
		}
	}
}

// TableNamer 允许实体自定义表名，优先于默认推导规则。
//
//	func (u *User) TableName() string { return "app_user" }
type TableNamer interface {
	TableName() string
}

// tableRegistry 保存显式注册的表名：reflect.Type -> 表名。
var tableRegistry sync.Map

// RegisterTable 注册实体类型对应的表名。
func RegisterTable[T any](table string) {
	var zero T
	t := reflect.TypeOf(zero)
	for t != nil && t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t == nil {
		return
	}
	tableRegistry.Store(t, table)
}

// resolveTableName 解析表名：显式注册 > TableName() 接口 > 默认推导。
func resolveTableName(t reflect.Type, model any) string {
	if v, ok := tableRegistry.Load(t); ok {
		return v.(string)
	}
	if model != nil {
		if tn, ok := model.(TableNamer); ok {
			if name := tn.TableName(); name != "" {
				return name
			}
		}
	}
	return DefaultTableName(t.Name())
}

// tagFlags 从解析结果中取出所有无值 flag。
func tagFlags(opts map[string]string) []string {
	raw := opts["_tags"]
	if raw == "" {
		return nil
	}
	return strings.Split(raw, ",")
}

// parseTag 解析 `key:value;flag;key2:value2` 形式的标签。
// 下划线开头的 key 存放所有无值 flag。
func parseTag(tag string) map[string]string {
	out := map[string]string{}
	if tag == "" {
		return out
	}
	var flags []string
	for _, part := range strings.Split(tag, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if idx := strings.Index(part, ":"); idx >= 0 {
			out[strings.TrimSpace(part[:idx])] = strings.TrimSpace(part[idx+1:])
		} else {
			flags = append(flags, part)
		}
	}
	out["_tags"] = strings.Join(flags, ",")
	return out
}

func parseInt(s string) (int, error) {
	var n int
	_, err := fmt.Sscanf(s, "%d", &n)
	return n, err
}

// defaultColumnName 将 Go 字段名转为蛇形列名：UserID -> user_id, CreatedAt -> created_at。
func defaultColumnName(name string) string {
	if name == "" {
		return name
	}
	var b strings.Builder
	runes := []rune(name)
	for i, r := range runes {
		if r >= 'A' && r <= 'Z' {
			prevLower := i > 0 && (runes[i-1] < 'A' || runes[i-1] > 'Z')
			nextLower := i+1 < len(runes) && runes[i+1] >= 'a' && runes[i+1] <= 'z'
			if i > 0 && (prevLower || nextLower) {
				b.WriteByte('_')
			}
			b.WriteRune(r - 'A' + 'a')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// DefaultTableName 由实体名推导表名：User -> users，Category -> categories。
func DefaultTableName(entityName string) string {
	base := defaultColumnName(entityName)
	return Pluralize(base)
}

// 不可数名词，不做复数化。
var uncountable = map[string]bool{
	"news": true, "data": true, "info": true, "information": true,
	"series": true, "species": true, "equipment": true, "fish": true,
	"sheep": true, "deer": true, "metadata": true, "media": true,
}

// Pluralize 将英文单词复数化（与旧 gbatis 使用的 inflection 规则一致）。
func Pluralize(word string) string {
	if word == "" {
		return word
	}
	lower := strings.ToLower(word)
	if uncountable[lower] {
		return word
	}
	switch {
	case strings.HasSuffix(lower, "s"), strings.HasSuffix(lower, "x"),
		strings.HasSuffix(lower, "z"), strings.HasSuffix(lower, "ch"),
		strings.HasSuffix(lower, "sh"):
		return word + "es"
	case strings.HasSuffix(lower, "y") && len(word) > 1 && !isVowel(lower[len(lower)-2]):
		return word[:len(word)-1] + "ies"
	case strings.HasSuffix(lower, "f"):
		return word[:len(word)-1] + "ves"
	case strings.HasSuffix(lower, "fe"):
		return word[:len(word)-2] + "ves"
	default:
		return word + "s"
	}
}

func isVowel(c byte) bool {
	switch c {
	case 'a', 'e', 'i', 'o', 'u':
		return true
	}
	return false
}

// timeType 用于识别时间字段。
var timeType = reflect.TypeOf(time.Time{})

// IsTimeField 判断字段是否为 time.Time。
func (f *FieldMeta) IsTimeField() bool {
	return f != nil && f.GoType == timeType
}
