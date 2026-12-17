// Package metadata 负责实体元数据的解析与缓存。
//
// 实体通过 struct tag 声明字段与列的映射：
//
//	type User struct {
//	    ID   uint   `gbatis:"column:id;primaryKey;autoIncrement"`
//	    Name string `gbatis:"column:name;size:100;notNull"`
//	}
//
// 表名优先级：显式注册 > TableName() 接口 > 蛇形化 + 复数化。
package metadata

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
	DeleteValue    any            // 逻辑删除的「已删除」值
	NotDeleteValue any            // 逻辑删除的「未删除」值
	FillStrategy   FillStrategy   // 自动填充策略（对应 @TableField(fill=...)）
	UpdateStrategy UpdateStrategy // 更新策略（对应 @TableField(updateStrategy=...)）
	InsertStrategy UpdateStrategy // 插入策略（对应 @TableField(insertStrategy=...)）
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
	HandlerParam   string      // 转换器参数（typeHandler:名字:参数 里的参数部分）
	Comment        string
	Tags           []string
}

// FillStrategy 是自动填充策略（对齐 MyBatis-Plus 的 @TableField(fill=...)）。
type FillStrategy string

const (
	// FillNone 不自动填充。
	FillNone FillStrategy = ""
	// FillInsert 仅在插入时填充。
	FillInsert FillStrategy = "insert"
	// FillUpdate 仅在更新时填充。
	FillUpdate FillStrategy = "update"
	// FillInsertUpdate 插入与更新时都填充。
	FillInsertUpdate FillStrategy = "insert_update"
)

// UpdateStrategy 是字段的写入策略（对齐 MyBatis-Plus 的 @TableField(updateStrategy=...)）。
type UpdateStrategy string

const (
	// StrategyNotNull 零值不参与写入（不更新 / 不插入）。
	//
	// 需在字段上显式声明才生效（updateStrategy:not_null / insertStrategy:not_null）；
	// 未声明时保持「总是写入」的历史行为。
	StrategyNotNull UpdateStrategy = "not_null"
	// StrategyIgnored 零值也参与写入（写入零值本身）。
	StrategyIgnored UpdateStrategy = "ignored"
	// StrategyAlways 总是写入。
	StrategyAlways UpdateStrategy = "always"
)

// TypeHandler 负责自定义类型与数据库值之间的转换。
//
// 设计对齐 MyBatis-Plus 的 typeHandler：实体字段用 `typeHandler:xxx` 指定名称，
// 转换器全局注册。写入时 ToDB，读取时 FromDB。
type TypeHandler interface {
	// ToDB 把 Go 值转换成可写入数据库的值。
	ToDB(src any) (any, error)
	// FromDB 把数据库值转换成 Go 值并写入 dest。
	FromDB(src any, dest reflect.Value) error
}

// EntityTypeHandler 是能访问实体上下文的 TypeHandler。
//
// 用于「一个字段的值依赖另一个字段」的场景，例如加密字段的盲索引：
// 哈希列的值需要基于被加密字段的明文计算。
//
//	type User struct {
//	    Token     string `gbatis:"column:token;typeHandler:aes"`
//	    TokenHash string `gbatis:"column:token_hash;typeHandler:blind:token"`
//	}
type EntityTypeHandler interface {
	// ToDBEntity 把实体中 param 指定的字段转换成数据库值。
	//
	// param 为字段 tag 里 typeHandler 的参数部分（可为空）。
	ToDBEntity(src any, entity any, param string) (any, error)
}

// handlerRegistry 保存已注册的 TypeHandler。
var handlerRegistry sync.Map // name -> TypeHandler

// RegisterTypeHandler 注册一个 TypeHandler。
//
//	gbatis.RegisterTypeHandler("json", &gbatis.JSONHandler{})
func RegisterTypeHandler(name string, h TypeHandler) {
	handlerRegistry.Store(name, h)
}

// GetTypeHandler 按名称查找 TypeHandler。
func GetTypeHandler(name string) (TypeHandler, bool) {
	v, ok := handlerRegistry.Load(name)
	if !ok {
		return nil, false
	}
	return v.(TypeHandler), true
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

// tableMeta 是 MetaOfByTable 查找结果。
var tableMeta *ModelMeta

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
		// 带值的选项（key:value 形式），不在 _tags 里，需在 flags 循环外单独读取
		if v, ok := opts["fill"]; ok {
			f.FillStrategy = FillStrategy(v)
		}
		if v, ok := opts["fillStrategy"]; ok {
			f.FillStrategy = FillStrategy(v)
		}
		if v, ok := opts["updateStrategy"]; ok {
			f.UpdateStrategy = UpdateStrategy(v)
		}
		if v, ok := opts["update_strategy"]; ok {
			f.UpdateStrategy = UpdateStrategy(v)
		}
		if v, ok := opts["insertStrategy"]; ok {
			f.InsertStrategy = UpdateStrategy(v)
		}
		if v, ok := opts["insert_strategy"]; ok {
			f.InsertStrategy = UpdateStrategy(v)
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
			// 支持 typeHandler:名字 或 typeHandler:名字:参数
			handlerName, param := name, ""
			if idx := strings.Index(name, ":"); idx >= 0 {
				handlerName, param = name[:idx], name[idx+1:]
			}
			h, found := GetTypeHandler(handlerName)
			if !found {
				// 未注册的转换器：记录下来，在 MetaOf 阶段统一报错
				meta.unresolvedHandlers = append(meta.unresolvedHandlers,
					fmt.Sprintf("%s.%s: %s", t.Name(), sf.Name, handlerName))
			}
			f.TypeHandler = h
			f.HandlerParam = param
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
		// 逻辑删除配置（全局按列名指定 + 实体级 tag 覆盖）
		isSoft, delVal, notDelVal := resolveLogicDelete(f, opts)
		if isSoft {
			f.SoftDelete = true
			f.DeleteValue = delVal
			f.NotDeleteValue = notDelVal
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

// irregularPlurals 是不规则复数表。
//
// 表名推导需与 jBatis / hbatis / pbatis 保持一致，故收录常见不规则复数。
var irregularPlurals = map[string]string{
	"person":   "people",
	"man":      "men",
	"woman":    "women",
	"child":    "children",
	"tooth":    "teeth",
	"foot":     "feet",
	"goose":    "geese",
	"mouse":    "mice",
	"louse":    "lice",
	"ox":       "oxen",
	"sheep":    "sheep",
	"fish":     "fish",
	"deer":     "deer",
	"datum":    "data",
	"medium":   "media",
	"index":    "indices",
	"matrix":   "matrices",
	"vertex":   "vertices",
	"analysis": "analyses",
	"basis":    "bases",
	"crisis":   "crises",
	"thesis":   "theses",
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
	// 不规则复数优先
	if plural, ok := irregularPlurals[lower]; ok {
		// 保留原词的大小写风格（首字母大写时复数也大写）
		if word[0] >= 'A' && word[0] <= 'Z' {
			return strings.ToUpper(plural[:1]) + plural[1:]
		}
		return plural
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
func ResolveRelationKeys(rel *Relation, owner *ModelMeta, target *ModelMeta) error {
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

// SoftDeleteField 返回实体的软删除标记字段，没有则返回 nil。
func (m *ModelMeta) SoftDeleteField() *FieldMeta {
	if m == nil || !m.HasSoftDelete {
		return nil
	}
	for _, f := range m.Fields {
		if f.SoftDelete {
			return f
		}
	}
	return nil
}

// MetaOfByTable 按表名查找实体元数据。
//
// 供按条件删除 / 逻辑删除等场景使用：先按表名找到实体类型，再取其逻辑删除字段。
func MetaOfByTable(table string) (*ModelMeta, error) {
	metaRegistry.Range(func(_, v any) bool {
		m := v.(*ModelMeta)
		if strings.EqualFold(m.Table, table) {
			tableMeta = m
			return false
		}
		return true
	})
	if tableMeta != nil {
		return tableMeta, nil
	}
	return nil, fmt.Errorf("gbatis: 未找到表 %s 对应的实体元数据", table)
}
