package expr

// Equalities 收集表达式中可静态判定的等值条件（列名 → 值）。
//
// 只识别 AND 组合下的 "=" 条件：OR 分支里的等值并不能保证命中该列，
// 原生 SQL 片段（Raw / Exists）无法内省，一律视为未知。
//
// 典型用途是分片路由：判断 WHERE 是否携带分片键。
func Equalities(e Expr) map[string]any {
	out := make(map[string]any)
	collectEqualities(e, out)
	return out
}

func collectEqualities(e Expr, out map[string]any) {
	switch v := e.(type) {
	case *exprOp:
		if v.op == "=" && !v.negated {
			out[v.column] = v.value
		}
	case *exprGroup:
		// OR 组合不保证列等值成立，跳过
		if v.op != "AND" {
			return
		}
		for _, sub := range v.exprs {
			collectEqualities(sub, out)
		}
	}
}

// InLists 收集表达式中可静态判定的 IN 条件（列名 → 值列表）。
//
// 语义同 Equalities：只认 AND 组合下的 IN，OR 分支与原生 SQL 片段视为未知。
func InLists(e Expr) map[string][]any {
	out := make(map[string][]any)
	collectInLists(e, out)
	return out
}

func collectInLists(e Expr, out map[string][]any) {
	switch v := e.(type) {
	case *exprIn:
		if !v.not {
			out[v.column] = append(out[v.column], v.values...)
		}
	case *exprGroup:
		if v.op != "AND" {
			return
		}
		for _, sub := range v.exprs {
			collectInLists(sub, out)
		}
	}
}
