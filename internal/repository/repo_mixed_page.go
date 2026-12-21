package repository

import (
	"strings"

	"github.com/fan-video/fan-video/internal/model"
)

// ==================== 混合列表服务端分页 ====================
//
// 背景：历史 ListMixedFiltered 会把「全部电影 + 全部分集 + 全部剧集」拉进 Go 内存，
// 再过滤、排序、切片分页。分集数量通常是全库最大的表，库越大每次翻页越慢。
//
// 本文件把 movie / episode 的过滤、排序、分页下推到 SQLite（UNION ALL + LIMIT/OFFSET），
// 只有当前页的 (类型, ID) 引用跨越 DB 边界，再按 ID 批量回填完整对象。
//
// 为什么 series 没有完全下推：
//   - 同名剧集去重依赖 normalizeSeriesTitleForMerge（一串 Go 正则 + 噪声清洗），
//     SQLite 无法等价复现；
//   - 因此 series 仍由 service 层用 Go 去重并过滤后，把保留的 ID 列表传入本层；
//   - 去重只改 SeasonCount / EpisodeCount / UpdatedAt，不参与排序与过滤字段，
//     所以「哪些 series 入选、顺序如何」在 SQL 层仍与内存实现保持一致。
//
// 排序语义与历史 sortMixedItemsWithFilter 对齐：
//   主键(sort) → 二级 lower(title) → 三级 rid，方向统一（desc/asc）。
//   三级 rid 是为跨页稳定新增的确定性 tiebreak：历史用 SliceStable 保持输入顺序，
//   但输入顺序依赖查询返回顺序，翻页可能重复/漏项；用 rid 兜底更稳定。

// MixedPageQuery 混合列表分页查询条件（已由 service 层归一化）。
type MixedPageQuery struct {
	LibraryID       string
	ExcludeIDs      []string // 隐藏媒体库 ID（未指定 library_id 时生效）
	ContentType     string   // all / movie / series
	Query           string
	YearFrom        int
	YearTo          int
	Sort            string   // added / title / year / rating
	Order           string   // asc / desc
	IncludeEpisodes bool     // all 类型下把剧集展平为分集；仅 ContentType=all 生效
	SeriesIDs       []string // 已去重并过滤的 series ID（Go 层计算）
	Page            int
	Size            int
}

// MixedPageRef 当前页的一条引用：类型 + 主键。
type MixedPageRef struct {
	Type string
	ID   string
}

// MixedPageResult 分页结果与计数。
type MixedPageResult struct {
	Refs       []MixedPageRef
	Total      int64 // 展示集合总数（movie+series 或 movie+episode）
	MovieCount int   // 过滤后的电影数，与是否展平分集无关
}

// mixedPageCount 计数结果（display 集合上的聚合）。
type mixedPageCount struct {
	Total      int64 `gorm:"column:total"`
	MovieCount int64 `gorm:"column:movie_count"`
}

// mixedPageRow display 子查询返回的一行引用。
type mixedPageRow struct {
	Kind string `gorm:"column:kind"`
	RID  string `gorm:"column:rid"`
}

// ListMixedPage 返回混合列表当前页的引用、总数与电影数。
// 调用方需再用 GetMixedMediaByIDs 回填 media 详情，series 详情由 service 层内存对象提供。
func (r *MediaRepo) ListMixedPage(q MixedPageQuery) (*MixedPageResult, error) {
	result := &MixedPageResult{Refs: []MixedPageRef{}}

	branches, branchArgs := r.buildMixedDisplayBranches(q)
	if len(branches) == 0 {
		return result, nil
	}
	displaySQL := strings.Join(branches, " UNION ALL ")

	// 1) 计数：total + movie_count 一次聚合拿到。
	//    放在分页之外，保证越界页也能返回真实 total（窗口函数在空页上不会执行）。
	var cnt mixedPageCount
	countSQL := `SELECT COUNT(*) AS total, COALESCE(SUM(CASE WHEN kind = 'movie' THEN 1 ELSE 0 END), 0) AS movie_count FROM (` + displaySQL + `)`
	if err := r.db.Raw(countSQL, branchArgs...).Scan(&cnt).Error; err != nil {
		return nil, err
	}
	result.Total = cnt.Total
	result.MovieCount = int(cnt.MovieCount)

	// 2) 分页：只取当前页的 (类型, ID)，大幅降低跨 DB 传输的数据量。
	page := q.Page
	if page < 1 {
		page = 1
	}
	size := q.Size
	if size < 1 || size > 2000 {
		size = 20
	}
	pageArgs := append([]interface{}{}, branchArgs...)
	pageArgs = append(pageArgs, size, (page-1)*size)
	pageSQL := `SELECT kind, rid FROM (` + displaySQL + `) ORDER BY ` + mixedOrderBy(q) + ` LIMIT ? OFFSET ?`
	var rows []mixedPageRow
	if err := r.db.Raw(pageSQL, pageArgs...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result.Refs = append(result.Refs, MixedPageRef{Type: row.Kind, ID: row.RID})
	}
	return result, nil
}

// buildMixedDisplayBranches 构建 UNION ALL 的各分支 SQL 与参数。
// 分支组成与历史 ListMixedFiltered 的 items 组装规则一致：
//   - type=movie → 仅电影
//   - type=series → 仅剧集
//   - type=all + IncludeEpisodes → 电影 + 分集
//   - type=all（默认） → 电影 + 剧集
func (r *MediaRepo) buildMixedDisplayBranches(q MixedPageQuery) ([]string, []interface{}) {
	var branches []string
	var args []interface{}

	// 电影分支：过滤全部下推 SQL。
	if q.ContentType != "series" {
		where, wargs := mixedMovieWhere(q)
		branches = append(branches, `SELECT 'movie' AS kind, m.id AS rid, m.title AS stitle, m.created_at AS cat, m.year AS yr, m.rating AS rt FROM media m WHERE `+where)
		args = append(args, wargs...)
	}

	// 剧集分支：ID 已在 Go 层完成去重 + 过滤，这里只负责排序字段投影。
	// IncludeEpisodes 时展示集合是 movie+episode，不能有 series 分支（但计数仍含 series）。
	if q.ContentType != "movie" && !q.IncludeEpisodes && len(q.SeriesIDs) > 0 {
		ph := make([]string, len(q.SeriesIDs))
		for i, id := range q.SeriesIDs {
			ph[i] = "?"
			args = append(args, id)
		}
		branches = append(branches, `SELECT 'series' AS kind, s.id AS rid, s.title AS stitle, s.created_at AS cat, s.year AS yr, s.rating AS rt FROM series s WHERE s.id IN (`+strings.Join(ph, ",")+`)`)
	}

	// 分集分支：仅 all + IncludeEpisodes。year/rating 需回退到所属剧集，
	// 与 mixedItemYear / mixedItemRating 的语义一致。
	if q.ContentType == "all" && q.IncludeEpisodes {
		where, wargs := mixedEpisodeWhere(q)
		selectSQL := `SELECT 'episode' AS kind, m.id AS rid, m.title AS stitle, m.created_at AS cat, ` +
			`CASE WHEN m.year > 0 THEN m.year ELSE COALESCE(s.year, 0) END AS yr, ` +
			`CASE WHEN m.rating > 0 THEN m.rating ELSE COALESCE(s.rating, 0) END AS rt ` +
			`FROM media m LEFT JOIN series s ON s.id = m.series_id WHERE ` + where
		branches = append(branches, selectSQL)
		args = append(args, wargs...)
	}

	return branches, args
}

// mixedLibraryClause 生成媒体库过滤表达式（不含前导 AND），并按 SQL 出现顺序追加参数。
func mixedLibraryClause(q MixedPageQuery, alias string, args *[]interface{}) string {
	if q.LibraryID != "" {
		*args = append(*args, q.LibraryID)
		return alias + `.library_id = ?`
	}
	if len(q.ExcludeIDs) > 0 {
		ph := make([]string, len(q.ExcludeIDs))
		for i, id := range q.ExcludeIDs {
			ph[i] = "?"
			*args = append(*args, id)
		}
		return alias + `.library_id NOT IN (` + strings.Join(ph, ",") + `)`
	}
	return ""
}

// mixedMovieWhere 电影分支过滤条件（与 RecentNonEpisodeAll + mixedItemMatches 等价）。
func mixedMovieWhere(q MixedPageQuery) (string, []interface{}) {
	var args []interface{}
	clauses := []string{
		`(series_id = '' OR series_id IS NULL)`,
		`library_id != ''`,
		`(media_type IS NULL OR media_type = '' OR media_type != 'episode')`,
	}
	if lib := mixedLibraryClause(q, "m", &args); lib != "" {
		clauses = append(clauses, lib)
	}
	if q.YearFrom > 0 {
		clauses = append(clauses, `year >= ?`)
		args = append(args, q.YearFrom)
	}
	if q.YearTo > 0 {
		clauses = append(clauses, `year <= ?`)
		args = append(args, q.YearTo)
	}
	if q.Query != "" {
		clauses = append(clauses, `instr(lower(COALESCE(title, '') || ' ' || COALESCE(orig_title, '')), lower(?)) > 0`)
		args = append(args, q.Query)
	}
	return strings.Join(clauses, " AND "), args
}

// mixedEpisodeWhere 分集分支过滤条件（year/rating/title 回退到所属剧集）。
func mixedEpisodeWhere(q MixedPageQuery) (string, []interface{}) {
	var args []interface{}
	clauses := []string{
		`m.media_type = 'episode'`,
		`m.library_id != ''`,
	}
	if lib := mixedLibraryClause(q, "m", &args); lib != "" {
		clauses = append(clauses, lib)
	}
	if q.YearFrom > 0 {
		clauses = append(clauses, `CASE WHEN m.year > 0 THEN m.year ELSE COALESCE(s.year, 0) END >= ?`)
		args = append(args, q.YearFrom)
	}
	if q.YearTo > 0 {
		clauses = append(clauses, `CASE WHEN m.year > 0 THEN m.year ELSE COALESCE(s.year, 0) END <= ?`)
		args = append(args, q.YearTo)
	}
	if q.Query != "" {
		// 分集的 searchable = title + orig_title（回退剧集）+ 所属剧名。
		clauses = append(clauses, `instr(lower(COALESCE(m.title, '') || ' ' || `+
			`CASE WHEN COALESCE(m.orig_title, '') != '' THEN m.orig_title ELSE COALESCE(s.orig_title, '') END || ' ' || `+
			`COALESCE(s.title, '')), lower(?)) > 0`)
		args = append(args, q.Query)
	}
	return strings.Join(clauses, " AND "), args
}

// mixedOrderBy 生成排序表达式。字段白名单由 service 层 normalized() 保证，
// 这里再兜底一次，避免外部误传导致 SQL 注入。
//
// 关键：历史实现是对 movieItems / seriesItems 分别调用 applyMixedListFilter 排序，
// 再按顺序 append 组装，即「先按类型分组（movie→series 或 movie→episode），组内再排序」，
// 并非对合并集合做全局排序。为保持行为一致，SQL 必须把类型分组作为第一排序键。
// 组内 tiebreak 用 cat DESC 复现 SliceStable 的输入顺序（各 repo 均按 created_at DESC 加载）。
func mixedOrderBy(q MixedPageQuery) string {
	dir := "DESC"
	if q.Order == "asc" {
		dir = "ASC"
	}
	var primary string
	switch q.Sort {
	case "title":
		primary = "lower(stitle)"
	case "year":
		primary = "yr"
	case "rating":
		primary = "rt"
	default: // added
		primary = "cat"
	}
	typeRank := `CASE kind WHEN 'movie' THEN 0 WHEN 'series' THEN 1 WHEN 'episode' THEN 2 ELSE 3 END`
	return typeRank + ` ASC, ` + primary + " " + dir + ", lower(stitle) " + dir + ", cat DESC, rid " + dir
}

// GetMixedMediaByIDs 按 ID 批量回填 media 详情（含所属剧集），保持与旧路径一致的对象结构。
func (r *MediaRepo) GetMixedMediaByIDs(ids []string) ([]model.Media, error) {
	if len(ids) == 0 {
		return []model.Media{}, nil
	}
	ph := make([]string, len(ids))
	args := make([]interface{}, len(ids))
	for i, id := range ids {
		ph[i] = "?"
		args[i] = id
	}
	var media []model.Media
	err := r.db.Preload("Series").Where(`id IN (`+strings.Join(ph, ",")+`)`, args...).Find(&media).Error
	return media, err
}
