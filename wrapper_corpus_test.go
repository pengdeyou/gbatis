package gbatis_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"gitee.com/gbatis/gbatis/v2/dialect"
	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/wrapper"
)

// 跨语言 Wrapper 语料（家族共用同一份 ✓）。
//
// 语料副本：wrapper_corpus/corpus.json（本体 ✓）
// 其它语言的副本在各自仓库（Java / PHP / Python / Rust ✓）。
//
// 断言的是**结构**（条件条数 + 参数 + 顺序 ✓）——
// SQL 文本各语言渲染不同（引号 / 占位符 ✓）所以不断言 SQL 串 ✓。
type wrapperCase struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Ops   []op   `json:"ops"`
	Select       []string `json:"select"`
	OrderByAsc   []string `json:"order_by_asc"`
	OrderByDesc  []string `json:"order_by_desc"`
	GroupBy      []string `json:"group_by"`
	Sets         []op     `json:"sets"`
	Expect       expect   `json:"expect"`
}

type op struct {
	Op         string `json:"op"`
	Column     string `json:"column"`
	Value      any    `json:"value"`
	Conditions []op   `json:"conditions"`
	Condition  *op    `json:"condition"`
}

type expect struct {
	LeafCount int   `json:"leaf_count"`
	Params    []any `json:"params"`
	SetCount  int   `json:"set_count"`
}

// 数一个表达式里的叶子谓词数 ✓（口径在 expr 包里 ✓ 各语言共用同一套 ✓）。
func leafCount(e expr.Expr) int { return expr.LeafCount(e) }

func loadWrapperCorpus(t *testing.T) []wrapperCase {
	t.Helper()
	path := filepath.Join("wrapper_corpus", "corpus.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读语料失败：%v", err)
	}
	var doc struct {
		Cases []wrapperCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("解析语料失败：%v", err)
	}
	if len(doc.Cases) == 0 {
		t.Fatalf("语料为空")
	}
	return doc.Cases
}

// 构造一个表达式的条件。
func buildExpr(o op) expr.Expr {
	switch o.Op {
	case "eq":
		return expr.Eq(o.Column, o.Value)
	case "ne":
		return expr.Neq(o.Column, o.Value)
	case "gt":
		return expr.Gt(o.Column, o.Value)
	case "ge":
		return expr.Ge(o.Column, o.Value)
	case "lt":
		return expr.Lt(o.Column, o.Value)
	case "le":
		return expr.Le(o.Column, o.Value)
	case "like":
		return expr.Like(o.Column, fmt.Sprint(o.Value))
	case "like_left":
		return expr.Like(o.Column, "%"+fmt.Sprint(o.Value))
	case "like_right":
		return expr.Like(o.Column, fmt.Sprint(o.Value)+"%")
	case "not_like":
		return expr.NotLike(o.Column, fmt.Sprint(o.Value))
	case "in":
		return expr.In(o.Column, toAny(o.Value)...)
	case "not_in":
		return expr.NotIn(o.Column, toAny(o.Value)...)
	case "between":
		vals := toAny(o.Value)
		if len(vals) == 2 {
			return expr.Between(o.Column, vals[0], vals[1])
		}
	case "is_null":
		return expr.IsNull(o.Column)
	case "is_not_null":
		return expr.NotNull(o.Column)
	}
	return expr.Raw("1 = 1")
}

func toAny(v any) []any {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	return arr
}

// 按语料构造条件列表。
func buildConds(ops []op) []expr.Expr {
	var out []expr.Expr
	for _, o := range ops {
		switch o.Op {
		case "and":
			for _, c := range o.Conditions {
				out = append(out, buildExpr(c))
			}
		case "or":
			group := make([]expr.Expr, 0, len(o.Conditions))
			for _, c := range o.Conditions {
				group = append(group, buildExpr(c))
			}
			if len(group) == 1 {
				out = append(out, group[0])
			} else {
				out = append(out, expr.Or(group...))
			}
		case "not":
			if o.Condition != nil {
				out = append(out, expr.Not(buildExpr(*o.Condition)))
			}
		default:
			out = append(out, buildExpr(o))
		}
	}
	return out
}

// 渲染并取参数。
func renderParams(conds []expr.Expr) []any {
	d := dialect.SQLiteDialect{}
	var all []any
	offset := 0
	for _, c := range conds {
		_, params := c.Build(d, offset)
		all = append(all, params...)
		offset += len(params)
	}
	return all
}

func TestWrapperCorpus(t *testing.T) {
	for _, tc := range loadWrapperCorpus(t) {
		t.Run(tc.ID, func(t *testing.T) {
			conds := buildConds(tc.Ops)
			// **叶子谓词数** ✓（嵌套方式无关 ✓ 各语言一定相同 ✓）
			leaves := 0
			for _, c := range conds {
				leaves += leafCount(c)
			}
			if leaves != tc.Expect.LeafCount {
				t.Fatalf("叶子谓词数不对：期望 %d 实际 %d", tc.Expect.LeafCount, leaves)
			}

			params := renderParams(conds)
			if len(params) != len(tc.Expect.Params) {
				t.Fatalf("参数个数不对：期望 %v 实际 %v", tc.Expect.Params, params)
			}
			for i, want := range tc.Expect.Params {
				got := fmt.Sprint(params[i])
				exp := fmt.Sprint(want)
				// 数字在 JSON 里是 float64 ✓ 渲染成 "1" vs "1" ✓
				if got != exp && !(wrapperIsNumeric(want) && wrapperIsNumeric(got) && wrapperSameNumber(want, got)) {
					t.Fatalf("参数 %d 不对：期望 %v 实际 %v", i, want, params[i])
				}
			}
		})
	}
}

func wrapperIsNumeric(v any) bool {
	switch v.(type) {
	case float64, int, int64, json.Number:
		return true
	}
	return false
}

func wrapperSameNumber(a, b any) bool {
	af, aok := wrapperToFloat(a)
	bf, bok := wrapperToFloat(b)
	return aok && bok && af == bf
}

func wrapperToFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}

// 更新语料：设置列值与条件。
func TestWrapperCorpusUpdate(t *testing.T) {
	for _, tc := range loadWrapperCorpus(t) {
		if tc.Kind != "update" {
			continue
		}
		t.Run(tc.ID, func(t *testing.T) {
			w := wrapper.NewUpdateWrapper[struct{}]()
			for _, s := range tc.Sets {
				switch s.Op {
				case "set":
					w = w.Set(s.Column, s.Value)
				case "set_if_present":
					w = w.SetIfPresent(s.Column, s.Value)
				case "set_if_present_null":
					w = w.SetIfPresent(s.Column, nil)
				case "incr":
					w = w.Incr(s.Column, int(wrapperToFloatOr(s.Value)))
				case "decr":
					w = w.Decr(s.Column, int(wrapperToFloatOr(s.Value)))
				case "set_sql":
					// Go 侧的 SetSql 接的是「列 = 片段」整串 ✓
					w = w.SetSql(s.Column + " = " + fmt.Sprint(s.Value))
				}
			}
			if w.HasSet() != (tc.Expect.SetCount > 0) {
				t.Fatalf("是否有设置列不对：期望 %d", tc.Expect.SetCount)
			}
			actual := len(w.Sets()) + len(w.RawSets())
			if actual != tc.Expect.SetCount {
				t.Fatalf("设置列数不对：期望 %d 实际 %d", tc.Expect.SetCount, actual)
			}
		})
	}
}

func wrapperToFloatOr(v any) float64 {
	f, _ := wrapperToFloat(v)
	return f
}
