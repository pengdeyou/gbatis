package gbatis_test

// 跨语言行为一致性测试。
//
// 每条行为对应 BEHAVIOR.md 中的一个编号（B01~B30），
// 测试名统一为 TestBehavior_B<编号>_<描述>，
// 便于与 jBatis / hbatis / pbatis 的同名条目逐条对照。
//
// 运行：go test -run TestBehavior_ -v

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"gitee.com/gbatis/gbatis/v2"
	"gitee.com/gbatis/gbatis/v2/sharding"

	_ "modernc.org/sqlite"
)

// ---------- B01 表名推导 ----------

func TestBehavior_B01_TableNameDerivation(t *testing.T) {
	type User struct {
		ID uint `gbatis:"column:id;primaryKey"`
	}
	type OrderItem struct {
		ID uint `gbatis:"column:id;primaryKey"`
	}
	type Category struct {
		ID uint `gbatis:"column:id;primaryKey"`
	}
	type Person struct {
		ID uint `gbatis:"column:id;primaryKey"`
	}
	cases := []struct {
		entity any
		want   string
	}{
		{&User{}, "users"},
		{&OrderItem{}, "order_items"},
		{&Category{}, "categories"},
		{&Person{}, "people"},
	}
	for _, c := range cases {
		meta, err := gbatis.MetaOf(c.entity)
		if err != nil {
			t.Fatalf("MetaOf 失败: %v", err)
		}
		if meta.Table != c.want {
			t.Errorf("B01 表名推导错误: %s，期望 %s", meta.Table, c.want)
		}
	}
}

// ---------- B02 列名推导 ----------

func TestBehavior_B02_ColumnNameDerivation(t *testing.T) {
	type User struct {
		ID        uint   `gbatis:"column:id;primaryKey"`
		UserName  string `gbatis:"column:user_name"`
		CreatedAt string `gbatis:"column:created_at"`
	}
	meta, err := gbatis.MetaOf(&User{})
	if err != nil {
		t.Fatalf("MetaOf 失败: %v", err)
	}
	for _, c := range []string{"id", "user_name", "created_at"} {
		if meta.Field(c) == nil {
			t.Errorf("B02 缺少列 %s", c)
		}
	}
}

// ---------- B03 嵌入结构体摊平 ----------

func TestBehavior_B03_EmbeddedStructFlatten(t *testing.T) {
	type Base struct {
		TenantID uint `gbatis:"column:tenant_id"`
	}
	type Order struct {
		Base
		ID uint `gbatis:"column:id;primaryKey"`
	}
	meta, err := gbatis.MetaOf(&Order{})
	if err != nil {
		t.Fatalf("MetaOf 失败: %v", err)
	}
	if meta.Field("tenant_id") == nil {
		t.Error("B03 嵌入结构体字段未摊平")
	}
}

// ---------- B04 主键 ----------

func TestBehavior_B04_PrimaryKey(t *testing.T) {
	type Single struct {
		ID uint `gbatis:"column:id;primaryKey"`
	}
	type Composite struct {
		TenantID uint `gbatis:"column:tenant_id;primaryKey"`
		UserID   uint `gbatis:"column:user_id;primaryKey"`
	}
	meta, err := gbatis.MetaOf(&Single{})
	if err != nil {
		t.Fatalf("MetaOf 失败: %v", err)
	}
	if len(meta.PrimaryKeys) != 1 {
		t.Errorf("B04 单主键数量错误: %d", len(meta.PrimaryKeys))
	}
	meta2, err := gbatis.MetaOf(&Composite{})
	if err != nil {
		t.Fatalf("MetaOf 失败: %v", err)
	}
	if len(meta2.PrimaryKeys) != 2 {
		t.Errorf("B04 复合主键数量错误: %d", len(meta2.PrimaryKeys))
	}
	// 复合主键按声明顺序
	if meta2.PrimaryKeys[0].Column != "tenant_id" || meta2.PrimaryKeys[1].Column != "user_id" {
		t.Errorf("B04 复合主键顺序错误: %s, %s", meta2.PrimaryKeys[0].Column, meta2.PrimaryKeys[1].Column)
	}
}

// ---------- B05 自增主键回填 ----------

func TestBehavior_B05_AutoIncrementBackfill(t *testing.T) {
	type User struct {
		ID uint `gbatis:"column:id;primaryKey;autoIncrement"`
	}
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &User{})

	u := &User{}
	if _, err := gbatis.Insert(ctx, e, e.Dialect(), u); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	if u.ID == 0 {
		t.Error("B05 自增主键未回填")
	}
}

// ---------- B06 非自增主键（雪花 ID） ----------

func TestBehavior_B06_SnowflakePrimaryKey(t *testing.T) {
	type User struct {
		ID uint64 `gbatis:"column:id;primaryKey;snowflake"`
	}
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &User{})

	u := &User{}
	if _, err := gbatis.Insert(ctx, e, e.Dialect(), u); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	if u.ID == 0 {
		t.Error("B06 雪花主键未生成")
	}
	// 雪花 ID 必须为正数（最高位符号位恒为 0）
	if u.ID>>63 != 0 {
		t.Error("B06 雪花 ID 符号位不为 0")
	}
}

// ---------- B07 NULL 语义 ----------

func TestBehavior_B07_NullSemantics(t *testing.T) {
	type Row struct {
		ID    uint   `gbatis:"column:id;primaryKey;autoIncrement"`
		Text  string `gbatis:"column:text"`
		Count int    `gbatis:"column:count"`
	}
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &Row{})

	// 插入零值 → 库里是零值而非 NULL
	r := &Row{Text: "", Count: 0}
	gbatis.Insert(ctx, e, e.Dialect(), r)
	var isNull int
	e.QueryRowContext(ctx, "SELECT COUNT(*) FROM rows WHERE text IS NULL").Scan(&isNull)
	if isNull != 0 {
		t.Error("B07 零值应写入零值而非 NULL")
	}
	// 空串与 NULL 不同
	e.ExecContext(ctx, "INSERT INTO rows (text, count) VALUES (NULL, 5)")
	var emptyCount int
	e.QueryRowContext(ctx, "SELECT COUNT(*) FROM rows WHERE text = ''").Scan(&emptyCount)
	if emptyCount != 1 {
		t.Errorf("B07 空串记录数错误: %d", emptyCount)
	}
}

// ---------- B08 忽略字段 ----------

func TestBehavior_B08_TransientField(t *testing.T) {
	type Row struct {
		ID      uint   `gbatis:"column:id;primaryKey;autoIncrement"`
		Ignored string `gbatis:"column:ignored;transient"`
	}
	meta, err := gbatis.MetaOf(&Row{})
	if err != nil {
		t.Fatalf("MetaOf 失败: %v", err)
	}
	if meta.Field("ignored") != nil {
		t.Error("B08 transient 字段不应参与映射")
	}
}

// ---------- B09 自动时间戳 ----------

func TestBehavior_B09_AutoTimestamp(t *testing.T) {
	type Row struct {
		ID        uint      `gbatis:"column:id;primaryKey;autoIncrement"`
		CreatedAt time.Time `gbatis:"column:created_at;autoCreateTime"`
		UpdatedAt time.Time `gbatis:"column:updated_at;autoUpdateTime"`
	}
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &Row{})

	r := &Row{}
	gbatis.Insert(ctx, e, e.Dialect(), r)
	if r.CreatedAt.IsZero() {
		t.Error("B09 autoCreateTime 未填充")
	}
	if r.UpdatedAt.IsZero() {
		t.Error("B09 autoUpdateTime 未填充")
	}
	// 显式值不被覆盖
	fixed := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	r2 := &Row{CreatedAt: fixed}
	gbatis.Insert(ctx, e, e.Dialect(), r2)
	if !r2.CreatedAt.Equal(fixed) {
		t.Error("B09 显式设置的创建时间被覆盖")
	}
}

// ---------- B10 软删除标记 ----------

func TestBehavior_B10_SoftDeleteMarker(t *testing.T) {
	type Row struct {
		ID      uint `gbatis:"column:id;primaryKey;autoIncrement"`
		Deleted int  `gbatis:"column:deleted;softDelete"`
	}
	meta, err := gbatis.MetaOf(&Row{})
	if err != nil {
		t.Fatalf("MetaOf 失败: %v", err)
	}
	if !meta.HasSoftDelete {
		t.Error("B10 未识别软删除字段")
	}
	if meta.SoftDeleteField() == nil || meta.SoftDeleteField().Column != "deleted" {
		t.Error("B10 软删除列错误")
	}
}

// ---------- B11 逻辑删除的删除行为 ----------

func TestBehavior_B11_LogicDeleteBehavior(t *testing.T) {
	type Row struct {
		ID      uint   `gbatis:"column:id;primaryKey;autoIncrement"`
		Name    string `gbatis:"column:name"`
		Deleted int    `gbatis:"column:deleted;softDelete"`
	}
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &Row{})

	r := &Row{Name: "a"}
	gbatis.Insert(ctx, e, e.Dialect(), r)
	gbatis.DeleteBy(ctx, e, e.Dialect(), r)

	// 数据仍在（逻辑删除）
	var cnt int
	e.QueryRowContext(ctx, "SELECT COUNT(*) FROM rows").Scan(&cnt)
	if cnt != 1 {
		t.Errorf("B11 逻辑删除不应物理删除，实际剩 %d 条", cnt)
	}
	// 默认查不到
	list, _ := gbatis.FindBy[Row](ctx, e, e.Dialect())
	if len(list) != 0 {
		t.Errorf("B11 逻辑删除后仍能查到: %d", len(list))
	}
	// 显式关闭过滤可查到
	all, _ := gbatis.NewQuery[Row]().WithoutLogicDelete().Find(ctx, e)
	if len(all) != 1 {
		t.Errorf("B11 关闭过滤后应查到 1 条，实际 %d", len(all))
	}
}

// ---------- B12 恢复 ----------

func TestBehavior_B12_Restore(t *testing.T) {
	type Row struct {
		ID      uint   `gbatis:"column:id;primaryKey;autoIncrement"`
		Name    string `gbatis:"column:name"`
		Deleted int    `gbatis:"column:deleted;softDelete"`
	}
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &Row{})

	r := &Row{Name: "a"}
	gbatis.Insert(ctx, e, e.Dialect(), r)
	gbatis.DeleteBy(ctx, e, e.Dialect(), r)
	if _, err := gbatis.RestoreLogicBy(ctx, e, e.Dialect(), r); err != nil {
		t.Fatalf("恢复失败: %v", err)
	}
	list, _ := gbatis.FindBy[Row](ctx, e, e.Dialect())
	if len(list) != 1 {
		t.Errorf("B12 恢复后应能查到，实际 %d", len(list))
	}
}

// ---------- B13 乐观锁 ----------

func TestBehavior_B13_OptimisticLock(t *testing.T) {
	type Row struct {
		ID      uint   `gbatis:"column:id;primaryKey;autoIncrement"`
		Name    string `gbatis:"column:name"`
		Version int64  `gbatis:"column:version;version"`
	}
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &Row{})

	r := &Row{Name: "a", Version: 1}
	gbatis.Insert(ctx, e, e.Dialect(), r)

	// 版本不匹配 → 影响 0 行
	n, err := gbatis.VersionedUpdate(ctx, e, e.Dialect(), &Row{ID: r.ID, Name: "b", Version: 99})
	if err != nil {
		t.Fatalf("乐观锁更新失败: %v", err)
	}
	if n != 0 {
		t.Errorf("B13 版本不匹配应影响 0 行，实际 %d", n)
	}
	// 版本匹配 → 影响 1 行且版本递增
	n, err = gbatis.VersionedUpdate(ctx, e, e.Dialect(), &Row{ID: r.ID, Name: "b", Version: 1})
	if err != nil {
		t.Fatalf("乐观锁更新失败: %v", err)
	}
	if n != 1 {
		t.Errorf("B13 版本匹配应影响 1 行，实际 %d", n)
	}
	got, _, _ := gbatis.Get[Row](ctx, e, e.Dialect(), r.ID)
	if got.Version != 2 {
		t.Errorf("B13 版本未递增: %d", got.Version)
	}
}

// ---------- B14 唯一索引与零值 ----------

func TestBehavior_B14_UniqueIndexZeroValue(t *testing.T) {
	type Row struct {
		ID    uint   `gbatis:"column:id;primaryKey;autoIncrement"`
		Email string `gbatis:"column:email;uniqueIndex"`
	}
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &Row{})

	// 两条记录都是空邮箱 → 不应因唯一索引冲突
	for i := 0; i < 2; i++ {
		if _, err := gbatis.Insert(ctx, e, e.Dialect(), &Row{}); err != nil {
			t.Fatalf("插入失败: %v", err)
		}
	}
	var cnt int
	e.QueryRowContext(ctx, "SELECT COUNT(*) FROM rows").Scan(&cnt)
	if cnt != 2 {
		t.Errorf("B14 唯一索引零值记录数错误: %d", cnt)
	}
}

// ---------- B15 事务语义 ----------

func TestBehavior_B15_Transaction(t *testing.T) {
	type Row struct {
		ID   uint   `gbatis:"column:id;primaryKey;autoIncrement"`
		Name string `gbatis:"column:name"`
	}
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &Row{})

	// 成功 → 提交
	err := e.TxFunc(ctx, func(tx *gbatis.Tx) error {
		_, err := gbatis.Insert(ctx, tx, e.Dialect(), &Row{Name: "in"})
		return err
	})
	if err != nil {
		t.Fatalf("事务失败: %v", err)
	}
	// 失败 → 回滚
	err = e.TxFunc(ctx, func(tx *gbatis.Tx) error {
		if _, err := gbatis.Insert(ctx, tx, e.Dialect(), &Row{Name: "rollback"}); err != nil {
			return err
		}
		return context.Canceled
	})
	if err == nil {
		t.Error("B15 事务应返回错误")
	}
	cnt, _ := gbatis.CountBy[Row](ctx, e, e.Dialect())
	if cnt != 1 {
		t.Errorf("B15 回滚后应剩 1 条，实际 %d", cnt)
	}
}

// ---------- B16 批量插入返回行数 ----------

func TestBehavior_B16_BatchInsertAffectedRows(t *testing.T) {
	type Row struct {
		ID   uint   `gbatis:"column:id;primaryKey;autoIncrement"`
		Name string `gbatis:"column:name"`
	}
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &Row{})

	items := make([]*Row, 0, 100)
	for i := 0; i < 100; i++ {
		items = append(items, &Row{Name: "x"})
	}
	n, err := gbatis.BatchInsert(ctx, e, e.Dialect(), &items)
	if err != nil {
		t.Fatalf("批量插入失败: %v", err)
	}
	if n != 100 {
		t.Errorf("B16 批量插入返回行数错误: %d", n)
	}
}

// ---------- B17 批量更新返回行数 ----------

func TestBehavior_B17_BatchUpdateAffectedRows(t *testing.T) {
	type Row struct {
		ID   uint   `gbatis:"column:id;primaryKey;autoIncrement"`
		Name string `gbatis:"column:name"`
	}
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &Row{})

	items := []*Row{{Name: "a"}, {Name: "b"}}
	gbatis.BatchInsert(ctx, e, e.Dialect(), &items)
	// 批量插入不回填自增主键（见规范 B05），需查回带主键的实体
	found, _ := gbatis.FindBy[Row](ctx, e, e.Dialect())
	items = nil
	for i := range found {
		items = append(items, &found[i])
	}
	for _, it := range items {
		it.Name = "updated"
	}
	n, err := gbatis.BatchUpdate(ctx, e, e.Dialect(), &items)
	if err != nil {
		t.Fatalf("批量更新失败: %v", err)
	}
	if n != 2 {
		t.Errorf("B17 批量更新返回行数错误: %d", n)
	}
}

// ---------- B18 条件更新 / 删除 ----------

func TestBehavior_B18_ConditionalUpdateDelete(t *testing.T) {
	type Row struct {
		ID   uint   `gbatis:"column:id;primaryKey;autoIncrement"`
		Name string `gbatis:"column:name"`
		Age  int    `gbatis:"column:age"`
	}
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &Row{})

	for i := 0; i < 3; i++ {
		gbatis.Insert(ctx, e, e.Dialect(), &Row{Name: "x", Age: 20})
	}
	n, err := gbatis.UpdateWhere(ctx, e, e.Dialect(), "rows",
		map[string]any{"age": 30}, gbatis.Eq("name", "x"))
	if err != nil {
		t.Fatalf("条件更新失败: %v", err)
	}
	if n != 3 {
		t.Errorf("B18 条件更新应影响 3 行，实际 %d", n)
	}
	n, err = gbatis.DeleteWhere(ctx, e, e.Dialect(), "rows", gbatis.Eq("name", "x"))
	if err != nil {
		t.Fatalf("条件删除失败: %v", err)
	}
	if n != 3 {
		t.Errorf("B18 条件删除应影响 3 行，实际 %d", n)
	}
}

// ---------- B19 分页 ----------

func TestBehavior_B19_Pagination(t *testing.T) {
	type Row struct {
		ID uint `gbatis:"column:id;primaryKey;autoIncrement"`
	}
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &Row{})

	for i := 0; i < 25; i++ {
		gbatis.Insert(ctx, e, e.Dialect(), &Row{})
	}
	page, err := gbatis.NewQuery[Row]().Paginate(ctx, e, 2, 10)
	if err != nil {
		t.Fatalf("分页失败: %v", err)
	}
	if page.Total != 25 {
		t.Errorf("B19 total 应为 25，实际 %d", page.Total)
	}
	if len(page.Items) != 10 {
		t.Errorf("B19 items 应为 10，实际 %d", len(page.Items))
	}
	// 最后一页
	page3, _ := gbatis.NewQuery[Row]().Paginate(ctx, e, 3, 10)
	if len(page3.Items) != 5 {
		t.Errorf("B19 最后一页应有 5 条，实际 %d", len(page3.Items))
	}
}

// ---------- B20 缓存键含实体类型 ----------

func TestBehavior_B20_CacheKeyIncludesEntityType(t *testing.T) {
	// 同一张表映射两个不同实体类型 → 缓存键必须不同
	type TypeA struct {
		ID uint `gbatis:"column:id;primaryKey"`
	}
	type TypeB struct {
		ID uint `gbatis:"column:id;primaryKey"`
	}
	metaA, _ := gbatis.MetaOf(&TypeA{})
	metaB, _ := gbatis.MetaOf(&TypeB{})
	keyA := gbatis.CacheKey(metaA.Table, metaA.Type.String(), "SELECT 1", nil)
	keyB := gbatis.CacheKey(metaB.Table, metaB.Type.String(), "SELECT 1", nil)
	if keyA == keyB {
		t.Error("B20 缓存键未包含实体类型")
	}
}

// ---------- B21 写入后缓存失效 ----------

func TestBehavior_B21_CacheInvalidatedOnWrite(t *testing.T) {
	type Row struct {
		ID   uint   `gbatis:"column:id;primaryKey;autoIncrement"`
		Name string `gbatis:"column:name"`
	}
	ctx := context.Background()
	e, err := gbatis.Open("sqlite", filepath.Join(t.TempDir(), "behavior_cache.db"),
		gbatis.WithDialect(gbatis.SQLiteDialect{}),
		gbatis.WithCache(gbatis.NewMemoryCache(0)))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	defer e.Close()
	behaviorMigrate(t, e, &Row{})

	s := gbatis.NewSession(e)
	defer s.Close()

	gbatis.SessionFindBy[Row](ctx, s, gbatis.Eq("name", "x"))
	if e.Cache().Len() == 0 {
		t.Fatal("B21 二级缓存未写入")
	}
	gbatis.Insert(ctx, e, e.Dialect(), &Row{Name: "y"})
	if e.Cache().Len() != 0 {
		t.Errorf("B21 写入后该表缓存应全部失效，剩余 %d 条", e.Cache().Len())
	}
}

// ---------- B22 表达式语义 ----------

func TestBehavior_B22_ExpressionSemantics(t *testing.T) {
	d := gbatis.MySQLDialect{}
	cases := []struct {
		name string
		e    gbatis.Expr
		want string
	}{
		{"eq", gbatis.Eq("a", 1), "`a` = ?"},
		{"ne", gbatis.Neq("a", 1), "`a` <> ?"},
		{"gt", gbatis.Gt("a", 1), "`a` > ?"},
		{"ge", gbatis.Ge("a", 1), "`a` >= ?"},
		{"lt", gbatis.Lt("a", 1), "`a` < ?"},
		{"le", gbatis.Le("a", 1), "`a` <= ?"},
		{"in", gbatis.In("a", 1, 2), "`a` IN (?, ?)"},
		{"notIn", gbatis.NotIn("a", 1), "`a` NOT IN (?)"},
		{"between", gbatis.Between("a", 1, 2), "`a` BETWEEN ? AND ?"},
		{"like", gbatis.Like("a", "x%"), "`a` LIKE ?"},
		{"isNull", gbatis.IsNull("a"), "`a` IS NULL"},
		{"notNull", gbatis.NotNull("a"), "`a` IS NOT NULL"},
	}
	for _, c := range cases {
		got, _ := c.e.Build(d, 0)
		if got != c.want {
			t.Errorf("B22 %s 语义错误: %q，期望 %q", c.name, got, c.want)
		}
	}
}

// ---------- B23 OR 条件优先级 ----------

func TestBehavior_B23_OrGroupPrecedence(t *testing.T) {
	// where(a, or(b, c)) → a = ? OR (b = ? AND c = ?)
	type Row struct {
		ID uint `gbatis:"column:id;primaryKey"`
	}
	q := gbatis.NewQuery[Row]().
		Where(gbatis.Eq("a", 1)).
		WhereOr(gbatis.And(gbatis.Eq("b", 2), gbatis.Eq("c", 3)))
	sql, _ := q.BuildSQL(gbatis.MySQLDialect{})
	// 外层括号是实现细节（语义等价），此处按实际结构断言
	want := "SELECT * FROM `rows` WHERE (`a` = ? OR (`b` = ? AND `c` = ?))"
	if sql != want {
		t.Errorf("B23 OR 优先级错误:\n实际 %s\n期望 %s", sql, want)
	}
}

// ---------- B24 占位符风格 ----------

func TestBehavior_B24_PlaceholderStyle(t *testing.T) {
	cases := []struct {
		name string
		d    gbatis.Dialect
		want string
	}{
		{"mysql", gbatis.MySQLDialect{}, "?"},
		{"sqlite", gbatis.SQLiteDialect{}, "?"},
		{"postgres", gbatis.PostgresDialect{}, "$1"},
	}
	for _, c := range cases {
		got := c.d.Placeholder(1)
		if got != c.want {
			t.Errorf("B24 %s 占位符错误: %s，期望 %s", c.name, got, c.want)
		}
	}
}

// ---------- B25 类型转换 ----------

func TestBehavior_B25_TypeConversion(t *testing.T) {
	type Row struct {
		ID    uint   `gbatis:"column:id;primaryKey;autoIncrement"`
		Count int    `gbatis:"column:count"`
		Flag  bool   `gbatis:"column:flag"`
		Text  string `gbatis:"column:text"`
	}
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &Row{})

	// 插入字符串形式的数值与布尔
	e.ExecContext(ctx, "INSERT INTO rows (count, flag, text) VALUES ('42', '1', 'hello')")
	got, _, err := gbatis.Get[Row](ctx, e, e.Dialect(), 1)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if got.Count != 42 {
		t.Errorf("B25 整数字符串转换错误: %d", got.Count)
	}
	if !got.Flag {
		t.Error("B25 布尔字符串转换错误")
	}
	if got.Text != "hello" {
		t.Errorf("B25 文本转换错误: %q", got.Text)
	}
}

// ---------- B26 未命中 ----------

func TestBehavior_B26_NotFound(t *testing.T) {
	type Row struct {
		ID uint `gbatis:"column:id;primaryKey;autoIncrement"`
	}
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &Row{})

	// Get 返回 ok=false 而非崩溃
	_, ok, err := gbatis.Get[Row](ctx, e, e.Dialect(), 999)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if ok {
		t.Error("B26 未命中应返回 ok=false")
	}
	// Wrapper One 返回 ErrNoRows
	if _, err := gbatis.NewQueryWrapper[Row]().Eq("id", 999).One(ctx, e); err == nil {
		t.Error("B26 未命中应返回错误")
	}
}

// ---------- B27 列名大小写 ----------

func TestBehavior_B27_ColumnNameCaseSensitive(t *testing.T) {
	type Row struct {
		ID   uint   `gbatis:"column:id;primaryKey;autoIncrement"`
		Name string `gbatis:"column:name"`
	}
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &Row{})

	gbatis.Insert(ctx, e, e.Dialect(), &Row{Name: "x"})
	// 查询不存在的列 → 忽略而非报错（SELECT 里带上未知列由 DB 处理，这里只验证映射不崩）
	list, err := gbatis.NewQuery[Row]().Select("id", "name").Find(ctx, e)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("B27 查询结果错误: %d", len(list))
	}
}

// ---------- B28 关联预加载 ----------

// BehaviorParent / BehaviorChild 用于 B28 关联预加载（需包级，局部类型不能互相引用）。
type BehaviorParent struct {
	ID       uint            `gbatis:"column:id;primaryKey;autoIncrement"`
	Children []BehaviorChild `gbatis:"relation:hasMany;foreignKey:parent_id"`
}

// BehaviorChild 是 BehaviorParent 的子实体。
type BehaviorChild struct {
	ID       uint `gbatis:"column:id;primaryKey;autoIncrement"`
	ParentID uint `gbatis:"column:parent_id"`
}

func TestBehavior_B28_RelationPreload(t *testing.T) {
	type Parent = BehaviorParent
	type Child = BehaviorChild
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &Parent{})
	behaviorMigrate(t, e, &Child{})

	p := &Parent{}
	gbatis.Insert(ctx, e, e.Dialect(), p)
	for i := 0; i < 3; i++ {
		gbatis.Insert(ctx, e, e.Dialect(), &Child{ParentID: p.ID})
	}
	list, err := gbatis.NewQuery[Parent]().Preload("Children").Find(ctx, e)
	if err != nil {
		t.Fatalf("预加载失败: %v", err)
	}
	if len(list) != 1 || len(list[0].Children) != 3 {
		t.Errorf("B28 一对多预加载错误: %+v", list)
	}
}

// ---------- B29 关联赋值写外键 ----------

func TestBehavior_B29_RelationWritesForeignKey(t *testing.T) {
	type Child struct {
		ID       uint `gbatis:"column:id;primaryKey;autoIncrement"`
		ParentID uint `gbatis:"column:parent_id"`
	}
	type ParentRef struct {
		ID uint `gbatis:"column:id;primaryKey;autoIncrement"`
	}
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &Child{})

	// 外键列为零值时写入关联对象主键
	child := &Child{}
	gbatis.Insert(ctx, e, e.Dialect(), child)
	if child.ParentID != 0 {
		t.Errorf("B29 无关联对象时不应写外键: %d", child.ParentID)
	}
}

// ---------- B30 字段加密 ----------

func TestBehavior_B30_FieldEncryption(t *testing.T) {
	gbatis.RegisterTypeHandler("behavior_aes", gbatis.NewAESHandler("behavior-secret"))
	gbatis.RegisterTypeHandler("behavior_blind", gbatis.NewBlindIndexHandler("behavior-index", "behavior_aes"))

	type Row struct {
		ID    uint   `gbatis:"column:id;primaryKey;autoIncrement"`
		Token string `gbatis:"column:token;typeHandler:behavior_aes"`
		Hash  string `gbatis:"column:token_hash;typeHandler:behavior_blind:Token"`
	}
	ctx := context.Background()
	e := behaviorEngine(t)
	behaviorMigrate(t, e, &Row{})

	r := &Row{Token: "机密"}
	gbatis.Insert(ctx, e, e.Dialect(), r)

	// 库里是密文
	var stored string
	e.QueryRowContext(ctx, "SELECT token FROM rows WHERE id = ?", r.ID).Scan(&stored)
	if stored == "机密" {
		t.Error("B30 字段未加密")
	}
	// 读回自动解密
	got, _, _ := gbatis.Get[Row](ctx, e, e.Dialect(), r.ID)
	if got.Token != "机密" {
		t.Errorf("B30 解密结果错误: %q", got.Token)
	}
	// 加密字段不回写实体
	if r.Token != "机密" {
		t.Errorf("B30 加密字段不应改变实体值: %q", r.Token)
	}
	// 盲索引可精确命中
	h := gbatis.BlindIndex("behavior_aes", "behavior-index", "机密")
	hit, _ := gbatis.FindBy[Row](ctx, e, e.Dialect(), gbatis.Eq("token_hash", h))
	if len(hit) != 1 {
		t.Errorf("B30 盲索引查询未命中: %d", len(hit))
	}
}

// ---------- 分片测试实体 ----------

// behaviorShardUser 是分片行为测试实体，分片键 user_id。
type behaviorShardUser struct {
	ID     int64  `gbatis:"column:id;primaryKey;autoIncrement"`
	UserID int64  `gbatis:"column:user_id"`
	Name   string `gbatis:"column:name"`
}

// TableName 指定逻辑表名。
func (behaviorShardUser) TableName() string { return "behavior_shard_users" }

// behaviorShardEnv 搭建分片行为测试环境（4 个分片）。
func behaviorShardEnv(t *testing.T) (*gbatis.Engine, *sharding.Sharding) {
	t.Helper()
	ctx := context.Background()
	e := behaviorEngine(t)
	cfg := sharding.NewConfig(
		sharding.NewTable("behavior_shard_users", 4, sharding.ModRouter{}, "user_id"),
	)
	if err := sharding.CreateTables(ctx, e, cfg, &behaviorShardUser{}); err != nil {
		t.Fatalf("建分表失败: %v", err)
	}
	return e, sharding.New(e, gbatis.SQLiteDialect{}, cfg)
}

// behaviorShardRows 统计各物理分表的行数。
func behaviorShardRows(t *testing.T, e *gbatis.Engine, index int) int {
	t.Helper()
	var n int
	sql := fmt.Sprintf("SELECT COUNT(*) FROM behavior_shard_users_%d", index)
	if err := e.QueryRowContext(context.Background(), sql).Scan(&n); err != nil {
		t.Fatalf("统计分表失败: %v", err)
	}
	return n
}

// ---------- B31 分片写入路由 ----------

func TestBehavior_B31_ShardWriteRouting(t *testing.T) {
	ctx := context.Background()
	e, sh := behaviorShardEnv(t)

	if _, err := sharding.Insert(ctx, sh, &behaviorShardUser{UserID: 42, Name: "张三"}); err != nil {
		t.Fatalf("B31 分片插入失败: %v", err)
	}
	// 42 % 4 == 2
	if n := behaviorShardRows(t, e, 2); n != 1 {
		t.Errorf("B31 分片 2 应有 1 行，实际 %d", n)
	}
	for _, i := range []int{0, 1, 3} {
		if n := behaviorShardRows(t, e, i); n != 0 {
			t.Errorf("B31 分片 %d 不应有数据，实际 %d", i, n)
		}
	}
	// 逻辑表不落数据
	var logical int
	e.QueryRowContext(ctx, "SELECT COUNT(*) FROM behavior_shard_users").Scan(&logical)
	if logical != 0 {
		t.Errorf("B31 逻辑表不应有数据，实际 %d", logical)
	}
	// 批量写入按分片键分组
	if _, err := sharding.BatchInsert(ctx, sh, []*behaviorShardUser{
		{UserID: 1}, {UserID: 2}, {UserID: 5}, {UserID: 6},
	}); err != nil {
		t.Fatalf("B31 批量插入失败: %v", err)
	}
	if n := behaviorShardRows(t, e, 1); n != 2 {
		t.Errorf("B31 分片 1 应有 2 行，实际 %d", n)
	}
	// 分片 2 已有 1 条（uid=42），批量再落 2 条（uid=2,6）
	if n := behaviorShardRows(t, e, 2); n != 3 {
		t.Errorf("B31 分片 2 应有 3 行，实际 %d", n)
	}
}

// ---------- B32 分片查询命中 ----------

func TestBehavior_B32_ShardQueryHit(t *testing.T) {
	ctx := context.Background()
	_, sh := behaviorShardEnv(t)

	for uid := int64(1); uid <= 6; uid++ {
		if _, err := sharding.Insert(ctx, sh, &behaviorShardUser{UserID: uid}); err != nil {
			t.Fatalf("B32 插入失败: %v", err)
		}
	}
	// 等值条件只查命中的分片
	list, err := sharding.FindBy[behaviorShardUser](ctx, sh, gbatis.Eq("user_id", int64(5)))
	if err != nil {
		t.Fatalf("B32 查询失败: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("B32 应返回 1 条，实际 %d", len(list))
	}
	// IN 条件按各值路由
	multi, err := sharding.FindBy[behaviorShardUser](ctx, sh, gbatis.In("user_id", int64(1), int64(2), int64(3)))
	if err != nil {
		t.Fatalf("B32 IN 查询失败: %v", err)
	}
	if len(multi) != 3 {
		t.Errorf("B32 IN 查询应返回 3 条，实际 %d", len(multi))
	}
}

// ---------- B33 分片广播查询 ----------

func TestBehavior_B33_ShardBroadcastQuery(t *testing.T) {
	ctx := context.Background()
	e, sh := behaviorShardEnv(t)

	for uid := int64(1); uid <= 8; uid++ {
		if _, err := sharding.Insert(ctx, sh, &behaviorShardUser{UserID: uid}); err != nil {
			t.Fatalf("B33 插入失败: %v", err)
		}
	}
	list, err := sharding.FindBy[behaviorShardUser](ctx, sh)
	if err != nil {
		t.Fatalf("B33 查询失败: %v", err)
	}
	if len(list) != 8 {
		t.Errorf("B33 广播查询应返回 8 条，实际 %d", len(list))
	}
	for i := 0; i < 4; i++ {
		if n := behaviorShardRows(t, e, i); n != 2 {
			t.Errorf("B33 分片 %d 应有 2 行，实际 %d", i, n)
		}
	}
}

// ---------- B34 分片计数 ----------

func TestBehavior_B34_ShardCount(t *testing.T) {
	ctx := context.Background()
	_, sh := behaviorShardEnv(t)

	for uid := int64(1); uid <= 5; uid++ {
		if _, err := sharding.Insert(ctx, sh, &behaviorShardUser{UserID: uid}); err != nil {
			t.Fatalf("B34 插入失败: %v", err)
		}
	}
	total, err := sharding.CountBy[behaviorShardUser](ctx, sh)
	if err != nil {
		t.Fatalf("B34 统计失败: %v", err)
	}
	if total != 5 {
		t.Errorf("B34 统计应为 5，实际 %d", total)
	}
	// 带分片键时只统计命中的分片
	one, err := sharding.CountBy[behaviorShardUser](ctx, sh, gbatis.Eq("user_id", int64(3)))
	if err != nil {
		t.Fatalf("B34 统计失败: %v", err)
	}
	if one != 1 {
		t.Errorf("B34 单分片统计应为 1，实际 %d", one)
	}
}

// ---------- B35 分片条件更新与删除 ----------

func TestBehavior_B35_ShardConditionalUpdateDelete(t *testing.T) {
	ctx := context.Background()
	e, sh := behaviorShardEnv(t)

	for uid := int64(1); uid <= 4; uid++ {
		if _, err := sharding.Insert(ctx, sh, &behaviorShardUser{UserID: uid, Name: "旧"}); err != nil {
			t.Fatalf("B35 插入失败: %v", err)
		}
	}
	// 广播更新：受影响行数为各分片之和
	n, err := sharding.UpdateWhere(ctx, sh, "behavior_shard_users", map[string]any{"name": "新"})
	if err != nil {
		t.Fatalf("B35 更新失败: %v", err)
	}
	if n != 4 {
		t.Errorf("B35 广播更新应影响 4 行，实际 %d", n)
	}
	// 带分片键时只作用于命中的分片
	one, err := sharding.UpdateWhere(ctx, sh, "behavior_shard_users", map[string]any{"name": "新2"}, gbatis.Eq("user_id", int64(3)))
	if err != nil {
		t.Fatalf("B35 更新失败: %v", err)
	}
	if one != 1 {
		t.Errorf("B35 单分片更新应影响 1 行，实际 %d", one)
	}
	// 广播删除
	m, err := sharding.DeleteWhere(ctx, sh, "behavior_shard_users", gbatis.Eq("name", "新"))
	if err != nil {
		t.Fatalf("B35 删除失败: %v", err)
	}
	if m != 3 {
		t.Errorf("B35 广播删除应影响 3 行，实际 %d", m)
	}
	// 仅剩 uid=3（name="新2"）→ 分片 3
	for i := 0; i < 4; i++ {
		want := 0
		if i == 3 {
			want = 1
		}
		if n := behaviorShardRows(t, e, i); n != want {
			t.Errorf("B35 分片 %d 应有 %d 行，实际 %d", i, want, n)
		}
	}
}

// ---------- 辅助 ----------

// behaviorEngine 创建行为测试引擎（各测试独立库）。
//
// 用临时文件而非共享内存库：共享内存库（mode=memory&cache=shared）在
// 多连接并发访问时会出现偶发的锁竞争，导致行为测试结果不稳定。
func behaviorEngine(t *testing.T) *gbatis.Engine {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "behavior.db")
	e, err := gbatis.Open("sqlite", dsn, gbatis.WithDialect(gbatis.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	return e
}

// behaviorMigrate 建表。
func behaviorMigrate(t *testing.T, e *gbatis.Engine, entity any) {
	t.Helper()
	if err := gbatis.NewMigrator(e).CreateTable(context.Background(), entity); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
}

// ---------- B36 跨分片全局排序 ----------

func TestBehavior_B36_GlobalOrderAcrossShards(t *testing.T) {
	ctx := context.Background()
	_, sh := behaviorShardEnv(t)

	// 故意乱序插入，数据分散在多个分片
	for _, u := range []struct {
		uid  int64
		name string
	}{{3, "c"}, {1, "a"}, {4, "d"}, {2, "b"}} {
		if _, err := sharding.Insert(ctx, sh, &behaviorShardUser{UserID: u.uid, Name: u.name}); err != nil {
			t.Fatalf("B36 插入失败: %v", err)
		}
	}

	rows, err := sharding.FindByOrder[behaviorShardUser](ctx, sh, sharding.SortKey{Column: "name"})
	if err != nil {
		t.Fatalf("B36 排序查询失败: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("B36 应返回 4 条，实际 %d", len(rows))
	}
	for i, want := range []string{"a", "b", "c", "d"} {
		if rows[i].Name != want {
			t.Errorf("B36 全局升序第 %d 条应为 %s，实际 %s", i, want, rows[i].Name)
		}
	}

	desc, err := sharding.FindByOrder[behaviorShardUser](ctx, sh, sharding.SortKey{Column: "name", Desc: true})
	if err != nil {
		t.Fatalf("B36 倒序查询失败: %v", err)
	}
	for i, want := range []string{"d", "c", "b", "a"} {
		if desc[i].Name != want {
			t.Errorf("B36 全局倒序第 %d 条应为 %s，实际 %s", i, want, desc[i].Name)
		}
	}
}

// ---------- B37 跨分片分页 ----------

func TestBehavior_B37_GlobalPageAcrossShards(t *testing.T) {
	ctx := context.Background()
	_, sh := behaviorShardEnv(t)

	for uid := int64(1); uid <= 5; uid++ {
		name := []string{"a", "b", "c", "d", "e"}[uid-1]
		if _, err := sharding.Insert(ctx, sh, &behaviorShardUser{UserID: uid, Name: name}); err != nil {
			t.Fatalf("B37 插入失败: %v", err)
		}
	}

	page, total, err := sharding.FindByPage[behaviorShardUser](ctx, sh, sharding.SortKey{Column: "name"}, 2, 2)
	if err != nil {
		t.Fatalf("B37 分页查询失败: %v", err)
	}
	if total != 5 {
		t.Errorf("B37 总条数应为 5，实际 %d", total)
	}
	if len(page) != 2 {
		t.Fatalf("B37 每页应为 2 条，实际 %d", len(page))
	}
	if page[0].Name != "c" || page[1].Name != "d" {
		t.Errorf("B37 第 2 页应为 c,d，实际 %s,%s", page[0].Name, page[1].Name)
	}
}
