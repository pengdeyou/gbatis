/*
 * Licensed to the AcmeStack under one or more contributor license
 * agreements. See the NOTICE file distributed with this work for
 * additional information regarding copyright ownership.
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *   http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package baseMapper

import (
	"database/sql"
	"runtime"
	"sync"

	"gitee.com/gbatis/gbatis"
)

// ==========================================
// goroutine-local 当前事务栈
// ==========================================
// 让 Tx/TxNested 在没有显式传 Db(tx) 的情况下也能识别嵌套。
//
// 工作原理：
//   - 外层 Tx/TxNested 调用前压栈 tx；调用后弹栈
//   - 内层 Tx/TxNested 检测到栈顶已有事务时，复用外层事务连接（gbatis 会自动 SAVEPOINT）
//   - map key 用 goroutine id（通过 runtime.Stack 抓取 — 简单可靠，避免引入第三方 GLS）
//
// 业务代码不需要感知；老代码不需要改。

var goroutineTxStack sync.Map // map[gid]*[]*gbatis.DB

// pushTx 把当前事务压入本 goroutine 的栈顶
func pushTx(tx *gbatis.DB) {
	gid := currentGID()
	old, _ := goroutineTxStack.LoadOrStore(gid, &[]*gbatis.DB{tx})
	stack := old.(*[]*gbatis.DB)
	*stack = append(*stack, tx)
}

// popTx 弹出本 goroutine 栈顶的事务
func popTx() {
	gid := currentGID()
	v, ok := goroutineTxStack.Load(gid)
	if !ok {
		return
	}
	stack := v.(*[]*gbatis.DB)
	if len(*stack) == 0 {
		return
	}
	*stack = (*stack)[:len(*stack)-1]
	if len(*stack) == 0 {
		goroutineTxStack.Delete(gid)
	}
}

// topTx 取本 goroutine 栈顶的事务（没有则 nil）
func topTx() *gbatis.DB {
	gid := currentGID()
	v, ok := goroutineTxStack.Load(gid)
	if !ok {
		return nil
	}
	stack := v.(*[]*gbatis.DB)
	if len(*stack) == 0 {
		return nil
	}
	return (*stack)[len(*stack)-1]
}

// currentGID 通过 runtime.Stack 抓取 goroutine id
// 参考 https://blog.sgmansfield.com/2015/12/goroutine-ids/
func currentGID() uint64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	// 格式: "goroutine 12345 [running]:"
	for i := 10; i < n; i++ {
		if buf[i] == ' ' {
			id := uint64(0)
			for j := 10; j < i; j++ {
				id = id*10 + uint64(buf[j]-'0')
			}
			return id
		}
	}
	return 0
}

// currentTxDb 拿当前事务的 db（栈顶的事务 db），不在事务中返回 nil
// 业务代码用：baseMapper.CurrentTxDb()
func CurrentTxDb() *gbatis.DB {
	return topTx()
}

// TxNested 嵌套事务
//
// 与 Tx 的区别：显式说明调用方预期处于"嵌套场景"（Service A 调 Service B 时都用 TxNested）。
// 底层委托给 gbatis.DB.Transaction，gbatis 在以下两种情况会自动处理：
//
//   1. 当前不在事务中 → 走 BEGIN ... COMMIT/ROLLBACK（与 Tx 一致）
//   2. 已在事务中（ConnPool 是 TxCommitter）→ 自动用 SAVEPOINT，失败只回滚到 savepoint
//
// 因此业务代码不需要关心自己是不是顶层 — 永远用 TxNested 即可。
//
// ⚠️ SAVEPOINT 需要驱动支持（MySQL/Postgres/SQLite 都支持）。SQL Server 用嵌套 BEGIN。
//    不支持的驱动会返回错误（db.Dialector 未实现 SavePointerDialectorInterface）。
//
// 用法：
//   // 顶层 service
//   err := baseMapper.TxNested(func(tx *gbatis.DB) error {
//       // 这里面再调另一个 service 的 TxNested 也安全：
//       return orderService.Create(tx, order)
//   })
//
// 旧 Tx 完全等价 — 老代码不需要改。
func TxNested(txFunc func(tx *gbatis.DB) error, opts ...OptionFunc) error {
	return Tx(txFunc, opts...)
}

// Tx 事务
//
// 增强点（v1.0.25+）：
//   - 支持 goroutine-local 嵌套事务识别。如果当前 goroutine 已经在某个 Tx/TxNested 内部，
//     新调用会自动复用外层事务连接（走 SAVEPOINT），避免"database is locked"竞争。
//   - 业务代码无感知；显式传 Db(tx) 仍然有效（优先级高于栈顶）。
func Tx(txFunc func(tx *gbatis.DB) error, opts ...OptionFunc) error {
	// 优先用 opts 中显式传入的 db（老用法）
	db := getDb(opts...)

	// 检查 db 本身是否已经是事务（显式 Db(tx) 场景）
	if _, ok := db.Statement.ConnPool.(gbatis.TxCommitter); ok {
		// 已经在事务中 — 直接调用 gbatis.Transaction，会自动 SAVEPOINT
		return db.Transaction(txFunc)
	}

	// 检查 goroutine-local 栈顶是否有事务
	if outer := topTx(); outer != nil {
		// 在外层事务里 — 把 outer 压栈，让内层 SAVEPOINT 能复用连接
		pushTx(outer)
		defer popTx()
		// outer 已是 TxCommitter 状态，调用 Transaction 会自动 SAVEPOINT
		return outer.Transaction(txFunc)
	}

	// 顶层事务 — 压栈，让内部嵌套调用能复用
	tx := db.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	pushTx(tx)
	defer popTx()
	return runTxFunc(tx, txFunc)
}

// runTxFunc 跑 fn, panic/error 都回滚
func runTxFunc(tx *gbatis.DB, fn func(tx *gbatis.DB) error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			tx.Rollback()
			panic(p)
		}
		if err != nil {
			tx.Rollback()
			return
		}
		if cErr := tx.Commit().Error; cErr != nil {
			err = cErr
		}
	}()
	return fn(tx)
}

// Commit 提交当前事务（与 gbatis.DB.Commit 对齐）
//
// 自动检测当前 goroutine 是否在事务中：栈顶有就用栈顶的 tx；否则用 opts 中的 db。
func Commit(opts ...OptionFunc) *gbatis.DB {
	if tx := topTx(); tx != nil {
		return tx.Commit()
	}
	db := getDb(opts...)
	return db.Commit()
}

// Rollback 回滚当前事务（与 gbatis.DB.Rollback 对齐）
func Rollback(opts ...OptionFunc) *gbatis.DB {
	if tx := topTx(); tx != nil {
		return tx.Rollback()
	}
	db := getDb(opts...)
	return db.Rollback()
}

// SavePoint 在当前事务内打一个保存点（嵌套 SAVEPOINT）
//
// 通常不需要直接调 — TxNested 已自动处理。
// 暴露给高级用户，比如在长事务中手动分段：
//
//   err := baseMapper.Tx(func(tx *gbatis.DB) error {
//       if err := doStep1(tx); err != nil {
//           baseMapper.RollbackTo("step1")
//           return err
//       }
//       baseMapper.SavePoint("step1")
//       // ...
//   })
func SavePoint(name string, opts ...OptionFunc) *gbatis.DB {
	if tx := topTx(); tx != nil {
		return tx.SavePoint(name)
	}
	db := getDb(opts...)
	return db.SavePoint(name)
}

// RollbackTo 回滚到指定 savepoint
//
// 与 Rollback() 不同：只回滚到 savepoint，不结束外层事务。
func RollbackTo(name string, opts ...OptionFunc) *gbatis.DB {
	if tx := topTx(); tx != nil {
		return tx.RollbackTo(name)
	}
	db := getDb(opts...)
	return db.RollbackTo(name)
}

// InTransaction 判断当前是否已经在事务中
//
// 用于业务代码根据上下文决定是否开启事务 / 复用现有事务。
// 例：
//   if !baseMapper.InTransaction() {
//       return baseMapper.TxNested(func(tx *gbatis.DB) error { ... })
//   }
//   // 已经在事务中, 直接用当前连接
func InTransaction(opts ...OptionFunc) bool {
	if topTx() != nil {
		return true
	}
	db := getDb(opts...)
	_, ok := db.Statement.ConnPool.(gbatis.TxCommitter)
	return ok
}

// WithTx 在事务中执行任意操作（用于 Service 内部"内部独立事务"场景）
//
// 比 TxNested 更轻：自动判断内外层，外层时开启新事务，内层时直接用当前事务。
//
// 用法 1 — 显式传当前事务 db：
//   baseMapper.WithTx(myTx, func(tx *gbatis.DB) (int, error) {
//       return baseMapper.SelectCount[entity.Order](q, baseMapper.Db(tx))
//   })
//
// 用法 2 — 不传 db，自动开新事务（顶层调用）：
//   baseMapper.WithTx(nil, func(tx *gbatis.DB) (int, error) { ... })
//
// 老代码完全不感知，老的 Tx 用法继续工作。
func WithTx[T any](currentTx *gbatis.DB, fn func(tx *gbatis.DB) (T, error)) (T, error) {
	var zero T
	if currentTx != nil {
		if _, ok := currentTx.Statement.ConnPool.(gbatis.TxCommitter); ok {
			// 已在事务中：直接复用 currentTx, 不开新 Session（避免文件锁竞争）
			return fn(currentTx)
		}
	}
	// 不在事务中：开新事务
	var result T
	err := TxNested(func(tx *gbatis.DB) error {
		v, err := fn(tx)
		if err != nil {
			return err
		}
		result = v
		return nil
	})
	if err != nil {
		return zero, err
	}
	return result, nil
}

// _ 引用防止 sql 包被识别为未使用（Begin 用了）
var _ = sql.TxOptions{}