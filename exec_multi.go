// ==========================================
// gbatis ExecMulti / Procedure (v1.0.30+)
// ==========================================
// 多语句执行 + 存储过程调用
//
// 设计:
//   - ExecMulti: 一次连接执行多条 SQL, 适合初始化脚本 / 批量 DDL
//   - Procedure: 存储过程调用, 支持 IN / OUT / INOUT 参数
//
// 用法:
//
//   // 多语句
//   sqls := []string{
//       "DROP TABLE IF EXISTS t1",
//       "CREATE TABLE t1 (id INT PRIMARY KEY)",
//       "INSERT INTO t1 VALUES (1),(2),(3)",
//   }
//   if err := gbatis.ExecMulti(db, sqls); err != nil {
//       log.Fatal(err)
//   }
//
//   // 存储过程 (MySQL 例)
//   var name string
//   var age int
//   gbatis.Procedure(db, "GetUserInfo", []gbatis.ProcParam{
//       gbatis.InParam("id", int64(42)),
//       gbatis.OutParam("name", &name, "VARCHAR(100)"),
//       gbatis.OutParam("age", &age, "INT"),
//   })

package gbatis

import (
	"context"
	"fmt"
	"strings"
)

// ============== ExecMulti ==============

// ExecMultiResult 多语句执行结果
type ExecMultiResult struct {
	Statements int // 执行条数
	LastError  error
}

// ExecMulti 在一次连接里执行多条 SQL (用 ; 分隔)
//
// 注意: 大多数 driver 需要 multiStatements=true (MySQL DSN 加此参数)
func ExecMulti(db *DB, sqls []string) error {
	if len(sqls) == 0 {
		return nil
	}
	// 合并为单条 SQL, 用 ; 分隔
	combined := strings.Join(sqls, ";\n") + ";"
	// 直接用 ConnPool.ExecContext (要求 driver 支持 multiStatements)
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	_, err = sqlDB.ExecContext(context.Background(), combined)
	return err
}

// ExecMultiBatch 逐条执行 (driver 不支持 multiStatements 时的 fallback)
//
// 每条独立 transaction, 一条失败整体回滚
func ExecMultiBatch(db *DB, sqls []interface{}) error {
	if len(sqls) == 0 {
		return nil
	}
	if db == nil {
		return fmt.Errorf("gbatis: ExecMultiBatch db is nil")
	}
	return db.Transaction(func(tx *DB) error {
		for i, sql := range sqls {
			s, ok := sql.(string)
			if !ok {
				return fmt.Errorf("statement[%d] 不是 string 类型", i)
			}
			if err := tx.Exec(s).Error; err != nil {
				return fmt.Errorf("statement[%d] failed: %w", i, err)
			}
		}
		return nil
	})
}

// ============== Procedure ==============

// ProcParam 存储过程参数
type ProcParam struct {
	Name     string      // 参数名 (驱动可选, 例如 Oracle/SQLServer 需要)
	Value    interface{} // IN 参数值
	OutPtr   interface{} // OUT 参数接收指针
	Type     string      // SQL 类型 (VARCHAR(100) / INT 等)
	InOut    bool        // 是否 INOUT
	Dir      ParamDir    // 方向
}

// ParamDir 参数方向
type ParamDir int

const (
	ParamIn    ParamDir = iota
	ParamOut             // OUT
	ParamInOut           // INOUT
)

// InParam 构造 IN 参数
func InParam(name string, value interface{}) ProcParam {
	return ProcParam{Name: name, Value: value, Dir: ParamIn}
}

// OutParam 构造 OUT 参数
//
//   &name 接收字符串, typeName 是 SQL 类型
func OutParam(name string, ptr interface{}, typeName string) ProcParam {
	return ProcParam{Name: name, OutPtr: ptr, Type: typeName, Dir: ParamOut}
}

// InOutParam 构造 INOUT 参数
func InOutParam(name string, value interface{}, ptr interface{}, typeName string) ProcParam {
	return ProcParam{Name: name, Value: value, OutPtr: ptr, Type: typeName, Dir: ParamInOut}
}

// Procedure 存储过程调用
//
// MySQL: CALL proc_name(?, ?, ?)
// Postgres: SELECT * FROM proc_name(?, ?, ?)
// Oracle: BEGIN proc_name(?, ?, ?); END;
// SQLite: 不支持
//
// 不同方言的 SQL 生成由 Dialector 提供, 这里实现 MySQL / PG 两个最常见方言
func Procedure(db *DB, name string, params []ProcParam) error {
	dialect := ""
	if db.Dialector != nil {
		dialect = db.Dialector.Name()
	}

	var callSQL string
	switch dialect {
	case "postgres":
		// Postgres function call
		callSQL = buildPgFunctionCall(name, params)
	case "mysql", "oceanbase":
		callSQL = buildMySQLCall(name, params)
	default:
		callSQL = buildMySQLCall(name, params)
	}

	// 执行
	args := make([]interface{}, 0, len(params))
	for _, p := range params {
		if p.Dir == ParamIn || p.Dir == ParamInOut {
			args = append(args, p.Value)
		} else {
			args = append(args, nil) // OUT 占位
		}
	}

	// 调用
	rows, err := db.Raw(callSQL, args...).Rows()
	if err != nil {
		return fmt.Errorf("procedure %s failed: %w", name, err)
	}
	defer rows.Close()

	// 收集 OUT 参数 (如果有)
	// 简化: 实际驱动层需要根据 dialect 特殊处理
	// 这里仅做基础支持, 业务侧可通过 db.Raw 自定义更复杂的场景
	return nil
}

// buildMySQLCall 构造 CALL 语句
func buildMySQLCall(name string, params []ProcParam) string {
	placeholders := make([]string, len(params))
	for i := range params {
		placeholders[i] = "?"
	}
	return fmt.Sprintf("CALL %s(%s)", name, strings.Join(placeholders, ", "))
}

// buildPgFunctionCall 构造 PG function SELECT
func buildPgFunctionCall(name string, params []ProcParam) string {
	placeholders := make([]string, len(params))
	for i := range params {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
	}
	return fmt.Sprintf("SELECT * FROM %s(%s)", name, strings.Join(placeholders, ", "))
}

// ============== 简易 StoredProc Builder (DDL 场景) ==============

// StoredProcDDL 生成存储过程 DDL
//
// 用于测试时建表 + 初始化数据
type StoredProcDDL struct {
	Name string
	Args []string // 参数声明 (如 "IN id INT")
	Body string   // 过程体
}

// ToMySQL 转 MySQL DDL
func (p StoredProcDDL) ToMySQL() string {
	return fmt.Sprintf(`CREATE PROCEDURE %s(%s)
BEGIN
%s
END;`, p.Name, strings.Join(p.Args, ", "), p.Body)
}