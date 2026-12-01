package store

// disciplineDisplayAmountSQL 生成处分"展示累计值"的 SQL 表达式。
//
// 档位区间为左闭右开 [lower, upper)。当学期累计已越过该档上界时（例如补定稿
// 历史周导致累计从 3 跳到 11，[6,10) 档被整段跳过），展示该档位可达的最高次数
// upper-1，而不是越界的真实累计，避免"11 次给予警告"这类自相矛盾的表述。
// 最高档没有上界，始终保持真实累计。
func disciplineDisplayAmountSQL(alias string) string {
	upper := alias + ".evidence->'tier'->>'upper_bound'"
	return "CASE WHEN (" + upper + ") IS NOT NULL AND " + alias + ".accumulated_amount>=(" + upper + ")::numeric" +
		" THEN (" + upper + ")::numeric-1 ELSE " + alias + ".accumulated_amount END"
}
