/*
 * TxNested / Commit / Rollback / SavePoint / InTransaction / WithTx 测试
 */

package baseMapper

import (
	"errors"
	"testing"

	"gitee.com/gbatis/gbatis"
	"gitee.com/gbatis/gbatis/driver/sqlite"
)

type TxUser struct {
	ID   uint   `gbatis:"field:id;primaryKey;autoIncrement"`
	Name string `gbatis:"field:name;size:50"`
}

func setupTxDB(t *testing.T) {
	t.Helper()
	// 每个测试用独立的临时文件, 避免内存数据库连接隔离问题
	tmpFile := t.TempDir() + "/tx_test.db"
	db, err := gbatis.Open(sqlite.Open(tmpFile), &gbatis.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&TxUser{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	Init(db)
}

// 测试 1：老 Tx 行为不变（顶层事务）
func TestTx_BackwardCompat_TopLevel(t *testing.T) {
	setupTxDB(t)
	err := Tx(func(tx *gbatis.DB) error {
		tx.Create(&TxUser{Name: "alice"})
		return nil
	})
	if err != nil {
		t.Fatalf("tx failed: %v", err)
	}
	list, _ := SelectList[TxUser](nil)
	if len(list) != 1 || list[0].Name != "alice" {
		t.Fatalf("want alice, got %+v", list)
	}
}

// 测试 2：TxNested 顶层事务 + 提交
func TestTxNested_TopLevel_Commit(t *testing.T) {
	setupTxDB(t)
	err := TxNested(func(tx *gbatis.DB) error {
		tx.Create(&TxUser{Name: "bob"})
		return nil
	})
	if err != nil {
		t.Fatalf("TxNested failed: %v", err)
	}
	list, _ := SelectList[TxUser](nil)
	if len(list) != 1 || list[0].Name != "bob" {
		t.Fatalf("want bob, got %+v", list)
	}
}

// 测试 3：TxNested 顶层事务 + 返回错误 → 自动回滚
func TestTxNested_TopLevel_Rollback(t *testing.T) {
	setupTxDB(t)
	myErr := errors.New("故意失败")
	err := TxNested(func(tx *gbatis.DB) error {
		tx.Create(&TxUser{Name: "charlie"})
		return myErr
	})
	if !errors.Is(err, myErr) {
		t.Fatalf("want myErr, got %v", err)
	}
	list, _ := SelectList[TxUser](nil)
	if len(list) != 0 {
		t.Fatalf("rollback should leave 0 users, got %d", len(list))
	}
}

// 测试 4：TxNested 嵌套场景 — 外层提交, 内层回滚只影响内层
func TestTxNested_Nested_InnerRollbackOnly(t *testing.T) {
	setupTxDB(t)
	err := TxNested(func(outer *gbatis.DB) error {
		// 外层插入 dave
		outer.Create(&TxUser{Name: "dave"})

		// 内层 TxNested — 嵌套场景, 应走 SAVEPOINT
		innerErr := TxNested(func(inner *gbatis.DB) error {
			inner.Create(&TxUser{Name: "eve"})
			return errors.New("内层失败")
		})
		if innerErr == nil {
			t.Fatalf("内层应返回错误")
		}

		// 内层错误吞掉, 外层继续
		return nil
	})
	if err != nil {
		t.Fatalf("outer Tx failed: %v", err)
	}

	list, _ := SelectList[TxUser](nil)
	// 期望：dave 已提交 (外层), eve 未提交 (内层 SAVEPOINT 回滚)
	if len(list) != 1 {
		t.Fatalf("want 1 (dave), got %d (%+v)", len(list), list)
	}
	if list[0].Name != "dave" {
		t.Fatalf("want dave, got %s", list[0].Name)
	}
}

// 测试 5：TxNested 嵌套场景 — 内层错误向外冒泡, 整个事务回滚
func TestTxNested_Nested_OuterRollback(t *testing.T) {
	setupTxDB(t)
	err := TxNested(func(outer *gbatis.DB) error {
		outer.Create(&TxUser{Name: "outer-user"})

		// 内层失败, 错误返回给外层
		return TxNested(func(inner *gbatis.DB) error {
			inner.Create(&TxUser{Name: "inner-user"})
			return errors.New("内层失败")
		})
	})
	if err == nil {
		t.Fatalf("应返回错误")
	}

	list, _ := SelectList[TxUser](nil)
	if len(list) != 0 {
		t.Fatalf("外层应整体回滚, got %d users: %+v", len(list), list)
	}
}

// 测试 6：InTransaction 检测
func TestInTransaction_Detect(t *testing.T) {
	setupTxDB(t)

	// 顶层：不在事务中
	if InTransaction() {
		t.Fatal("顶层不应在事务中")
	}

	// 事务内：在事务中（需传 tx 才能识别）
	Tx(func(tx *gbatis.DB) error {
		if !InTransaction(Db(tx)) {
			t.Fatal("事务内应检测为 true")
		}
		return nil
	})
}

// 测试 7：Commit / Rollback 暴露
func TestCommit_Rollback_Manual(t *testing.T) {
	setupTxDB(t)

	// 手动提交（链式调用, 同一 tx 实例）
	tx := Begin()
	tx.Create(&TxUser{Name: "manual-commit"})
	if err := tx.Commit().Error; err != nil {
		t.Fatalf("commit failed: %v", err)
	}
	list, _ := SelectList[TxUser](nil)
	if len(list) != 1 {
		t.Fatalf("want 1, got %d", len(list))
	}

	// 手动回滚
	tx2 := Begin()
	tx2.Create(&TxUser{Name: "manual-rollback"})
	tx2.Rollback()
	list2, _ := SelectList[TxUser](nil)
	if len(list2) != 1 {
		t.Fatalf("rollback 应只剩 manual-commit, got %d", len(list2))
	}
}

// 测试 8：WithTx 顶层自动开事务
func TestWithTx_TopLevel_AutoBegin(t *testing.T) {
	setupTxDB(t)
	count, err := WithTx(nil, func(tx *gbatis.DB) (int64, error) {
		tx.Create(&TxUser{Name: "with-tx-1"})
		tx.Create(&TxUser{Name: "with-tx-2"})
		n, db := SelectCount[TxUser](nil, Db(tx))
		return n, db.Error
	})
	if err != nil {
		t.Fatalf("WithTx failed: %v", err)
	}
	if count != 2 {
		t.Fatalf("want 2, got %d", count)
	}
}

// 测试 9：WithTx 在已有事务中复用
func TestWithTx_ReuseExistingTx(t *testing.T) {
	setupTxDB(t)
	err := Tx(func(outer *gbatis.DB) error {
		outer.Create(&TxUser{Name: "outer-tx"})

		// WithTx 在事务内 — 应复用 outer, 不开新事务
		_, err := WithTx(outer, func(tx *gbatis.DB) (int64, error) {
			tx.Create(&TxUser{Name: "reuse-inner"})
			n, db := SelectCount[TxUser](nil, Db(tx))
			return n, db.Error
		})
		return err
	})
	if err != nil {
		t.Fatalf("outer tx failed: %v", err)
	}
	list, _ := SelectList[TxUser](nil)
	if len(list) != 2 {
		t.Fatalf("want 2 (outer + inner), got %d", len(list))
	}
}

// 测试 10：WithTx 错误传播 + 回滚
func TestWithTx_ErrorPropagation(t *testing.T) {
	setupTxDB(t)
	myErr := errors.New("业务失败")
	_, err := WithTx(nil, func(tx *gbatis.DB) (int, error) {
		tx.Create(&TxUser{Name: "rollback-me"})
		return 0, myErr
	})
	if !errors.Is(err, myErr) {
		t.Fatalf("want myErr, got %v", err)
	}
	list, _ := SelectList[TxUser](nil)
	if len(list) != 0 {
		t.Fatalf("want 0 (rollback), got %d", len(list))
	}
}