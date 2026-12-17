package engine_test

import (
	"context"
	"testing"

	"gitee.com/gbatis/gbatis/v2"
	"gitee.com/gbatis/gbatis/v2/interceptor"

	_ "modernc.org/sqlite"
)

// DSUser 是多数据源测试实体。
type DSUser struct {
	ID   uint   `gbatis:"column:id;primaryKey;autoIncrement"`
	Name string `gbatis:"column:name;size:100"`
}

// openDS 打开一个内存数据源并建表。
func openDS(t *testing.T, name string) *gbatis.Engine {
	t.Helper()
	e, err := gbatis.Open("sqlite", "file:"+name+"?mode=memory&cache=shared",
		gbatis.WithDialect(gbatis.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开数据源 %s 失败: %v", name, err)
	}
	t.Cleanup(func() { _ = e.Close() })
	if err := gbatis.NewMigrator(e).CreateTable(context.Background(), &DSUser{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	return e
}

func TestMultiEngine_WriteToMaster(t *testing.T) {
	ctx := context.Background()
	master := openDS(t, "ds_master")
	slave := openDS(t, "ds_slave")
	multi := gbatis.NewMultiEngine(master, slave)
	multi.SetReadWriteSplit(true)

	// 写操作走主库
	if _, err := gbatis.Insert(ctx, multi, master.Dialect(), &DSUser{Name: "写入"}); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	masterCnt, _ := gbatis.CountBy[DSUser](ctx, master, master.Dialect())
	slaveCnt, _ := gbatis.CountBy[DSUser](ctx, slave, slave.Dialect())
	if masterCnt != 1 {
		t.Errorf("数据应写入主库，主库 %d 条", masterCnt)
	}
	if slaveCnt != 0 {
		t.Errorf("从库不应有数据，实际 %d 条", slaveCnt)
	}
}

func TestMultiEngine_ReadFromSlave(t *testing.T) {
	ctx := context.Background()
	master := openDS(t, "rw_master")
	slave := openDS(t, "rw_slave")
	multi := gbatis.NewMultiEngine(master, slave)
	multi.SetReadWriteSplit(true)

	// 往从库塞一条数据
	if _, err := gbatis.Insert(ctx, slave, slave.Dialect(), &DSUser{Name: "从库数据"}); err != nil {
		t.Fatalf("插入失败: %v", err)
	}

	// 开启读写分离后，读操作走从库
	list, err := gbatis.FindBy[DSUser](ctx, multi, master.Dialect())
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(list) != 1 || list[0].Name != "从库数据" {
		t.Errorf("读操作未走从库: %+v", list)
	}
}

func TestMultiEngine_ExplicitDataSource(t *testing.T) {
	ctx := context.Background()
	master := openDS(t, "exp_master")
	slave := openDS(t, "exp_slave")
	multi := gbatis.NewMultiEngine(master, slave)
	multi.Register("replica", slave)

	gbatis.Insert(ctx, master, master.Dialect(), &DSUser{Name: "主库数据"})
	gbatis.Insert(ctx, slave, slave.Dialect(), &DSUser{Name: "从库数据"})

	// 显式指定数据源
	dctx := gbatis.WithDataSource(ctx, "replica")
	list, err := gbatis.FindBy[DSUser](dctx, multi, master.Dialect())
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(list) != 1 || list[0].Name != "从库数据" {
		t.Errorf("显式数据源未生效: %+v", list)
	}
	if gbatis.DataSourceFrom(dctx) != "replica" {
		t.Errorf("数据源名读取错误: %s", gbatis.DataSourceFrom(dctx))
	}
}

func TestMultiEngine_SlaveRoundRobin(t *testing.T) {
	ctx := context.Background()
	master := openDS(t, "rr_master")
	slave1 := openDS(t, "rr_slave1")
	slave2 := openDS(t, "rr_slave2")
	multi := gbatis.NewMultiEngine(master, slave1, slave2)
	multi.SetReadWriteSplit(true)

	gbatis.Insert(ctx, slave1, slave1.Dialect(), &DSUser{Name: "从库1"})
	gbatis.Insert(ctx, slave2, slave2.Dialect(), &DSUser{Name: "从库2"})

	// 轮询两个从库，两次查询应各命中一个
	seen := map[string]bool{}
	for i := 0; i < 4; i++ {
		list, err := gbatis.FindBy[DSUser](ctx, multi, master.Dialect())
		if err != nil {
			t.Fatalf("查询失败: %v", err)
		}
		for _, u := range list {
			seen[u.Name] = true
		}
	}
	if !seen["从库1"] || !seen["从库2"] {
		t.Errorf("从库轮询未生效，命中: %v", seen)
	}
}

func TestMultiEngine_UnknownDataSourceFallback(t *testing.T) {
	ctx := context.Background()
	master := openDS(t, "fb_master")
	multi := gbatis.NewMultiEngine(master)

	gbatis.Insert(ctx, master, master.Dialect(), &DSUser{Name: "主库数据"})

	// 未注册的数据源 → 默认回落主库
	dctx := gbatis.WithDataSource(ctx, "not_exist")
	list, err := gbatis.FindBy[DSUser](dctx, multi, master.Dialect())
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("未注册数据源应回落主库，实际查到 %d 条", len(list))
	}
}

func TestMultiEngine_InterceptorConsistency(t *testing.T) {
	// 回归：ORM 层先调 ApplyInterceptors 改写 SQL，再调 QueryContext 执行。
	// 若两者各自路由，会出现「改写落在 A 库、执行落到 B 库」的不一致，
	// 读写分离下会读错数据源。修复方式：拦截器统一用主库链，执行时才路由。
	ctx := context.Background()
	master := openDS(t, "ic_master")
	slave1 := openDS(t, "ic_slave1")
	slave2 := openDS(t, "ic_slave2")

	var intercepted []string
	spy := &interceptor.FuncInterceptor{Fn: func(ctx context.Context, c *interceptor.Context) error {
		intercepted = append(intercepted, c.SQL)
		return nil
	}}
	// 给主库装拦截器
	master.SetInterceptors(spy)

	multi := gbatis.NewMultiEngine(master, slave1, slave2)
	multi.SetReadWriteSplit(true)

	gbatis.Insert(ctx, slave1, slave1.Dialect(), &DSUser{Name: "从库1"})
	gbatis.Insert(ctx, slave2, slave2.Dialect(), &DSUser{Name: "从库2"})

	seen := map[string]bool{}
	for i := 0; i < 4; i++ {
		list, err := gbatis.FindBy[DSUser](ctx, multi, master.Dialect())
		if err != nil {
			t.Fatalf("查询失败: %v", err)
		}
		for _, u := range list {
			seen[u.Name] = true
		}
	}
	// 4 次查询轮询两个从库 → 两个从库都应命中
	if !seen["从库1"] || !seen["从库2"] {
		t.Errorf("从库轮询未生效，命中: %v（拦截调用 %d 次）", seen, len(intercepted))
	}
	// 每次查询只应触发一次拦截（若拦截也路由则次数与查询数不符）
	if len(intercepted) != 4 {
		t.Errorf("拦截次数应为 4，实际 %d", len(intercepted))
	}
}

func TestMultiEngine_Validate(t *testing.T) {
	master := openDS(t, "val_master")
	multi := gbatis.NewMultiEngine(master)
	if err := multi.Validate(); err != nil {
		t.Errorf("配置合法时不应报错: %v", err)
	}
	empty := gbatis.NewMultiEngine(nil)
	if err := empty.Validate(); err == nil {
		t.Error("缺少主库时应报错")
	}
}

func TestMultiEngine_TransactionUsesMaster(t *testing.T) {
	ctx := context.Background()
	master := openDS(t, "tx_master")
	slave := openDS(t, "tx_slave")
	multi := gbatis.NewMultiEngine(master, slave)
	multi.SetReadWriteSplit(true)

	err := multi.TxFunc(ctx, func(tx *gbatis.Tx) error {
		_, err := gbatis.Insert(ctx, tx, master.Dialect(), &DSUser{Name: "事务内"})
		return err
	})
	if err != nil {
		t.Fatalf("事务失败: %v", err)
	}
	masterCnt, _ := gbatis.CountBy[DSUser](ctx, master, master.Dialect())
	if masterCnt != 1 {
		t.Errorf("事务数据应在主库，实际 %d 条", masterCnt)
	}
}
