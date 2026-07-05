/*
 * RawScan / RawScanList / RawCount / RawPage 测试
 */

package baseMapper_test

import (
	"context"
	"testing"

	"gitee.com/gbatis/gbatis"
	"gitee.com/gbatis/gbatis/baseMapper"
	"gitee.com/gbatis/gbatis/driver/sqlite"
	"gitee.com/gbatis/gbatis/metadata"
)

type RawArticle struct {
	ID       uint   `gbatis:"field:id;primaryKey;autoIncrement"`
	Title    string `gbatis:"field:title;size:100"`
	Status   int    `gbatis:"field:status"`
	AuthorID uint   `gbatis:"field:author_id"`
	Views    int    `gbatis:"field:views"`
}

func setupRawDB(t *testing.T) *gbatis.DB {
	t.Helper()
	tmpFile := t.TempDir() + "/raw_test.db"
	db, err := gbatis.Open(sqlite.Open(tmpFile), &gbatis.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&RawArticle{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	articles := []*RawArticle{
		{ID: 1, Title: "Go ORM 实践", Status: 1, AuthorID: 100, Views: 1000},
		{ID: 2, Title: "微服务架构", Status: 1, AuthorID: 100, Views: 500},
		{ID: 3, Title: "数据库优化", Status: 2, AuthorID: 200, Views: 2000},
		{ID: 4, Title: "前端工程化", Status: 1, AuthorID: 200, Views: 300},
	}
	for _, a := range articles {
		db.Create(a)
	}
	return db
}

// TestRawScan_Basic 单行扫描
func TestRawScan_Basic(t *testing.T) {
	db := setupRawDB(t)
	baseMapper.Init(db)

	article, resultDb := baseMapper.RawScan[RawArticle](
		"SELECT id, title, status, author_id, views FROM raw_articles WHERE id = ?",
		[]any{1},
	)
	if resultDb.Error != nil {
		t.Fatalf("RawScan failed: %v", resultDb.Error)
	}
	if article == nil {
		t.Fatal("article is nil")
	}
	if article.Title != "Go ORM 实践" {
		t.Errorf("want 'Go ORM 实践', got '%s'", article.Title)
	}
	if article.Views != 1000 {
		t.Errorf("want views=1000, got %d", article.Views)
	}
}

// TestRawScan_NotFound 不存在的行
func TestRawScan_NotFound(t *testing.T) {
	db := setupRawDB(t)
	baseMapper.Init(db)

	article, resultDb := baseMapper.RawScan[RawArticle](
		"SELECT id, title, status, author_id, views FROM raw_articles WHERE id = ?",
		[]any{999},
	)
	if resultDb.Error != nil {
		t.Fatalf("RawScan error: %v", resultDb.Error)
	}
	if article == nil {
		t.Fatal("article should not be nil pointer")
	}
	// RawArticle 是值类型 Scan 出来的, 应当为"零值"
	if article.ID != 0 {
		t.Errorf("not found 应为零值, got ID=%d", article.ID)
	}
}

// TestRawScan_Map 返回 map 类型
func TestRawScan_Map(t *testing.T) {
	db := setupRawDB(t)
	baseMapper.Init(db)

	m, resultDb := baseMapper.RawScan[map[string]any](
		"SELECT id, title, views FROM raw_articles WHERE id = ?",
		[]any{1},
	)
	if resultDb.Error != nil {
		t.Fatalf("RawScan failed: %v", resultDb.Error)
	}
	if m == nil || len(*m) == 0 {
		t.Fatal("map is empty")
	}
	// 至少包含 title 字段
	if _, ok := (*m)["title"]; !ok {
		t.Errorf("map 应包含 'title' 字段, got %+v", *m)
	}
}

// TestRawScanList_Basic 多行扫描
func TestRawScanList_Basic(t *testing.T) {
	db := setupRawDB(t)
	baseMapper.Init(db)

	list, resultDb := baseMapper.RawScanList[RawArticle](
		"SELECT id, title, status, author_id, views FROM raw_articles WHERE status = ? ORDER BY id",
		[]any{1},
	)
	if resultDb.Error != nil {
		t.Fatalf("RawScanList failed: %v", resultDb.Error)
	}
	if len(list) != 3 {
		t.Fatalf("status=1 应有 3 条, got %d", len(list))
	}
	// 验证顺序
	if list[0].Title != "Go ORM 实践" {
		t.Errorf("want 'Go ORM 实践', got '%s'", list[0].Title)
	}
	if list[2].Title != "前端工程化" {
		t.Errorf("want '前端工程化', got '%s'", list[2].Title)
	}
}

// TestRawScanList_Empty 无结果
func TestRawScanList_Empty(t *testing.T) {
	db := setupRawDB(t)
	baseMapper.Init(db)

	list, resultDb := baseMapper.RawScanList[RawArticle](
		"SELECT id, title FROM raw_articles WHERE id > ?",
		[]any{9999},
	)
	if resultDb.Error != nil {
		t.Fatalf("RawScanList error: %v", resultDb.Error)
	}
	if len(list) != 0 {
		t.Errorf("期望空结果, got %d 条", len(list))
	}
}

// TestRawCount 统计
func TestRawCount(t *testing.T) {
	db := setupRawDB(t)
	baseMapper.Init(db)

	count, resultDb := baseMapper.RawCount(
		"SELECT COUNT(*) FROM raw_articles WHERE status = ?",
		[]any{1},
	)
	if resultDb.Error != nil {
		t.Fatalf("RawCount failed: %v", resultDb.Error)
	}
	if count != 3 {
		t.Errorf("status=1 应有 3 条, got %d", count)
	}
}

// TestRawCount_All 统计全部
func TestRawCount_All(t *testing.T) {
	db := setupRawDB(t)
	baseMapper.Init(db)

	count, resultDb := baseMapper.RawCount("SELECT COUNT(*) FROM raw_articles", nil)
	if resultDb.Error != nil {
		t.Fatalf("RawCount failed: %v", resultDb.Error)
	}
	if count != 4 {
		t.Errorf("应有 4 条, got %d", count)
	}
}

// TestRawPage 分页
func TestRawPage(t *testing.T) {
	db := setupRawDB(t)
	baseMapper.Init(db)

	page := &metadata.Page[RawArticle]{
		Current: 1,
		Size:    2,
	}

	page, resultDb := baseMapper.RawPage[RawArticle](page, `
		SELECT id, title, status, author_id, views FROM raw_articles WHERE status = ? ORDER BY id;
		SELECT COUNT(*) FROM raw_articles WHERE status = ?
	`, []any{1, 1})
	if resultDb.Error != nil {
		t.Fatalf("RawPage failed: %v", resultDb.Error)
	}
	if page.Total != 3 {
		t.Errorf("Total 期望 3, got %d", page.Total)
	}
	if len(page.Records) != 2 {
		t.Errorf("第 1 页 2 条, got %d", len(page.Records))
	}
	if len(page.RecordsMap) != 2 {
		t.Errorf("RecordsMap 应有 2 条, got %d", len(page.RecordsMap))
	}
}

// TestRawPage_SecondPage 翻页
func TestRawPage_SecondPage(t *testing.T) {
	db := setupRawDB(t)
	baseMapper.Init(db)

	page := &metadata.Page[RawArticle]{
		Current: 2,
		Size:    2,
	}

	page, resultDb := baseMapper.RawPage[RawArticle](page, `
		SELECT id, title FROM raw_articles WHERE status = ? ORDER BY id;
		SELECT COUNT(*) FROM raw_articles WHERE status = ?
	`, []any{1, 1})
	if resultDb.Error != nil {
		t.Fatalf("RawPage failed: %v", resultDb.Error)
	}
	if page.Total != 3 {
		t.Errorf("Total 期望 3, got %d", page.Total)
	}
	// 第 2 页剩 1 条
	if len(page.Records) != 1 {
		t.Errorf("第 2 页 1 条, got %d", len(page.Records))
	}
	if page.Records[0].Title != "前端工程化" {
		t.Errorf("want '前端工程化', got '%s'", page.Records[0].Title)
	}
}

// TestRawPage_NoSeparator 缺 ';' 分隔符应报错
func TestRawPage_NoSeparator(t *testing.T) {
	db := setupRawDB(t)
	baseMapper.Init(db)

	page := &metadata.Page[RawArticle]{
		Current: 1,
		Size:    2,
	}

	_, resultDb := baseMapper.RawPage[RawArticle](page,
		"SELECT * FROM raw_articles",
		nil,
	)
	if resultDb.Error == nil {
		t.Fatal("缺 ';' 分隔符应报错")
	}
}

// TestRawScan_WithCtx 验证 ctx 透传
func TestRawScan_WithCtx(t *testing.T) {
	db := setupRawDB(t)
	baseMapper.Init(db)

	// 业务侧用 ctx 来传 metadata (baseMapper 不强制, 只是 db 接受 ctx)
	ctx := context.WithValue(context.Background(), "test", "ok")
	_, resultDb := baseMapper.RawScan[RawArticle](
		"SELECT id, title FROM raw_articles WHERE id = ?",
		[]any{2},
		baseMapper.Db(db.WithContext(ctx)),
	)
	if resultDb.Error != nil {
		t.Fatalf("RawScan with ctx failed: %v", resultDb.Error)
	}
}

// TestSplitSQL 测试 SQL 拆分
func TestSplitSQL(t *testing.T) {
	cases := []struct {
		input string
		want  []string
	}{
		{"SELECT 1", []string{"SELECT 1"}},
		{"A;B", []string{"A", "B"}},
		{"SELECT 1; SELECT 2; SELECT 3", []string{"SELECT 1", "SELECT 2", "SELECT 3"}},
		{"", nil},
		{"  A  ;  B  ", []string{"A", "B"}},
	}
	for _, c := range cases {
		got := splitSQLForTest(c.input)
		if len(got) != len(c.want) {
			t.Errorf("splitSQL(%q) = %v, want %v", c.input, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("splitSQL(%q)[%d] = %q, want %q", c.input, i, got[i], c.want[i])
			}
		}
	}
}

// splitSQLForTest 内部暴露用于测试
func splitSQLForTest(s string) []string {
	return baseMapper.SplitSQLForTest(s)
}