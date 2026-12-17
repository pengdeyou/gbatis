package orm

import (
	"context"
	"gitee.com/gbatis/gbatis/v2/dialect"
	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/migrator"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// Article 带软删除与乐观锁字段。
type Article struct {
	ID        uint   `gbatis:"column:id;primaryKey;autoIncrement"`
	Title     string `gbatis:"column:title;size:200;notNull"`
	Body      string `gbatis:"column:body"`
	Deleted   bool   `gbatis:"column:deleted;default:false;softDelete"`
	Version   int64  `gbatis:"column:version;default:0;version"`
	CreatedAt string `gbatis:"column:created_at"`
}

func newArticleEngine(t *testing.T) *engine.Engine {
	t.Helper()
	e, err := engine.Open("sqlite", "file:article?mode=memory&cache=shared", engine.WithDialect(dialect.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开测试引擎失败: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	if err := migrator.NewMigrator(e).CreateTable(context.Background(), &Article{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	return e
}

func TestFeatures_SoftDelete(t *testing.T) {
	ctx := context.Background()
	e := newArticleEngine(t)

	a := &Article{Title: "标题", Body: "内容"}
	if _, err := Insert(ctx, e, dialect.SQLiteDialect{}, a); err != nil {
		t.Fatalf("插入失败: %v", err)
	}

	// 软删除
	n, err := DeleteSoft(ctx, e, dialect.SQLiteDialect{}, &Article{}, expr.Eq("id", a.ID))
	if err != nil {
		t.Fatalf("软删除失败: %v", err)
	}
	if n != 1 {
		t.Errorf("软删除行数错误: %d", n)
	}

	// 查询应自动过滤掉已删除记录
	cnt, err := CountBy[Article](ctx, e, dialect.SQLiteDialect{})
	if err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	if cnt != 0 {
		t.Errorf("软删除后查询应过滤，实际 %d", cnt)
	}

	// 恢复
	if _, err := RestoreSoft(ctx, e, dialect.SQLiteDialect{}, &Article{}, expr.Eq("id", a.ID)); err != nil {
		t.Fatalf("恢复失败: %v", err)
	}
	cnt, _ = CountBy[Article](ctx, e, dialect.SQLiteDialect{})
	if cnt != 1 {
		t.Errorf("恢复后应可见，实际 %d", cnt)
	}
}

func TestFeatures_OptimisticLock(t *testing.T) {
	ctx := context.Background()
	e := newArticleEngine(t)

	a := &Article{Title: "标题", Body: "内容"}
	if _, err := Insert(ctx, e, dialect.SQLiteDialect{}, a); err != nil {
		t.Fatalf("插入失败: %v", err)
	}

	a.Body = "新内容"
	n, err := VersionedUpdate(ctx, e, dialect.SQLiteDialect{}, a)
	if err != nil {
		t.Fatalf("乐观锁更新失败: %v", err)
	}
	if n != 1 {
		t.Errorf("乐观锁更新行数错误: %d", n)
	}
	if a.Version != 1 {
		t.Errorf("版本号未递增: %d", a.Version)
	}

	// 用过期版本再次更新 → 冲突
	stale := &Article{ID: a.ID, Body: "过期写入", Version: 0}
	stale.ID = a.ID
	n, err = VersionedUpdate(ctx, e, dialect.SQLiteDialect{}, stale)
	if err != nil {
		t.Fatalf("乐观锁更新失败: %v", err)
	}
	if n != 0 {
		t.Errorf("过期版本更新应影响 0 行，实际 %d", n)
	}
}

func TestFeatures_AutoFill(t *testing.T) {
	a := &Article{}
	now := time.Now()
	if err := AutoFill(a, now); err != nil {
		t.Fatalf("自动填充失败: %v", err)
	}
}
