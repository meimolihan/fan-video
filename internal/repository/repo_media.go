package repository

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/fan-video/fan-video/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ==================== MediaRepo ====================

type MediaRepo struct {
	db        *gorm.DB
	ftsEnabled bool // 是否成功初始化 FTS5 全文索引（失败时退回 LIKE 搜索）
}

// DB 返回底层数据库连接（供复杂查询使用）
func (r *MediaRepo) DB() *gorm.DB {
	return r.db
}

// Create 以 upsert 语义写入媒体记录。
//
// 以 (library_id, file_path) 作为唯一键：若该键已存在（例如并发扫描同一路径），
// 则更新既有行而非再次插入，并把 media.ID 刷新为既有行 ID，避免产生重复分集。
// 这样即使扫描器并发触发也只会留下一条记录，从数据库层面杜绝「目录 N 个视频却显示更多集」。
func (r *MediaRepo) Create(media *model.Media) error {
	// 本地精彩片段增量打标：只在新入库（INSERT 分支）时设定，配合下方 updateCols
	// 不包含 local_hl_status，重扫描 upsert 已存在影片时不会覆盖既有状态。
	// 远程流 / STRM 直接标记为不可生成，其余本地视频待生成。
	if media.LocalHLStatus == "" {
		ext := strings.ToLower(strings.TrimSpace(filepath.Ext(media.FilePath)))
		if media.StreamURL != "" || ext == ".strm" {
			media.LocalHLStatus = model.LocalHLStatusSkipped
		} else {
			media.LocalHLStatus = model.LocalHLStatusPending
		}
	}
	updateCols := []string{
		"title", "orig_title", "year", "overview", "poster_path", "backdrop_path",
		"rating", "runtime", "genres", "file_size", "media_type", "video_codec",
		"audio_codec", "resolution", "duration", "subtitle_paths", "stream_url",
		"stream_ua", "stream_referer", "stream_cookie", "stream_headers", "stream_refresh_url",
		"tm_db_id", "im_db_id", "douban_id", "bangumi_id", "premiered", "country",
		"language", "tagline", "studio", "trailer_url", "num", "sort_title",
		"outline", "original_plot", "mpaa", "country_code", "maker", "publisher",
		"label", "tags", "website", "release_date", "stack_group", "stack_order",
		"version_tag", "scrape_status", "scrape_attempts", "last_scrape_at",
		"collection_id", "series_id", "season_num", "episode_num", "episode_title",
		"is_personal", "updated_at",
	}
	err := r.db.Clauses(
		clause.OnConflict{
			Columns:   []clause.Column{{Name: "library_id"}, {Name: "file_path"}},
			DoUpdates: clause.AssignmentColumns(updateCols),
		},
	).Create(media).Error
	if err != nil {
		return err
	}
	// 无论走「插入」还是「更新既有行」分支，都以 (library_id, file_path) 回读真实 ID，
	// 保证调用方拿到的 media.ID 是真正落库的这一条，避免外键关联错行。
	var m model.Media
	if err := r.db.Select("id").Where("library_id = ? AND file_path = ?",
		media.LibraryID, media.FilePath).First(&m).Error; err == nil && m.ID != "" {
		media.ID = m.ID
	}
	return nil
}

func (r *MediaRepo) FindByID(id string) (*model.Media, error) {
	var media model.Media
	err := r.db.First(&media, "id = ?", id).Error
	return &media, err
}

func (r *MediaRepo) FindByFilePath(filePath string) (*model.Media, error) {
	var media model.Media
	err := r.db.Where("file_path = ?", filePath).First(&media).Error
	return &media, err
}

func (r *MediaRepo) ListByLibraryAndFileSize(libraryID string, fileSize int64) ([]model.Media, error) {
	var media []model.Media
	q := r.db.Where("library_id = ? AND file_size = ?", libraryID, fileSize)
	if fileSize <= 0 {
		q = r.db.Where("library_id = ?", libraryID)
	}
	err := q.Find(&media).Error
	return media, err
}

// ListByFilePaths 批量按 file_path IN (...) 加载。
//
// 用途：SmartRename / LazyIngest 等场景需要一次性把"路径→Media"映射拉齐，
// 避免在循环内逐条 SQL（N+1）。空切片会直接返回空 map，不会发起查询。
//
// 注意：分批限制 GORM/SQLite 的 IN 子句参数数量上限（默认 999），故每批 800。
func (r *MediaRepo) ListByFilePaths(filePaths []string) (map[string]*model.Media, error) {
	out := make(map[string]*model.Media, len(filePaths))
	if len(filePaths) == 0 {
		return out, nil
	}
	const batch = 800
	for i := 0; i < len(filePaths); i += batch {
		end := i + batch
		if end > len(filePaths) {
			end = len(filePaths)
		}
		var rows []model.Media
		if err := r.db.Where("file_path IN ?", filePaths[i:end]).Find(&rows).Error; err != nil {
			return nil, err
		}
		for j := range rows {
			m := rows[j]
			out[m.FilePath] = &m
		}
	}
	return out, nil
}

func (r *MediaRepo) List(page, size int, libraryID string, excludeLibraryIDs ...string) ([]model.Media, int64, error) {
	var media []model.Media
	var total int64

	query := r.db.Model(&model.Media{})
	if libraryID != "" {
		query = query.Where("library_id = ?", libraryID)
	} else if len(excludeLibraryIDs) > 0 {
		query = query.Where("library_id NOT IN ?", excludeLibraryIDs)
	}

	query.Count(&total)
	err := query.Order("created_at DESC").Offset((page - 1) * size).Limit(size).Find(&media).Error
	return media, total, err
}

func (r *MediaRepo) Recent(limit int, excludeLibraryIDs ...string) ([]model.Media, error) {
	var media []model.Media
	query := r.db.Model(&model.Media{})
	if len(excludeLibraryIDs) > 0 {
		query = query.Where("library_id NOT IN ?", excludeLibraryIDs)
	}
	err := query.Order("created_at DESC").Limit(limit).Find(&media).Error
	return media, err
}

func (r *MediaRepo) Search(keyword string, page, size int, excludeLibraryIDs ...string) ([]model.Media, int64, error) {
	if keyword == "" {
		return nil, 0, nil
	}
	if r.ftsEnabled {
		if media, total, err := r.searchWithFTS(keyword, page, size, excludeLibraryIDs...); err == nil {
			return media, total, nil
		}
		// FTS 查询异常时降级到 LIKE 路径，保证搜索始终可用。
	}

	var media []model.Media
	var total int64

	// 改进搜索：支持多字段搜索（标题、原始标题、类型），并按相关性排序
	query := r.db.Model(&model.Media{}).Where(
		"title LIKE ? OR orig_title LIKE ? OR genres LIKE ?",
		"%"+keyword+"%", "%"+keyword+"%", "%"+keyword+"%",
	)
	if len(excludeLibraryIDs) > 0 {
		query = query.Where("library_id NOT IN ?", excludeLibraryIDs)
	}
	query.Count(&total)
	// 优先显示标题精确匹配的结果，然后按评分降序。
	// 注意：ORDER BY 不支持 GORM 参数绑定，keyword 需安全处理后再拼入 SQL 字面量，
	// 通过转义单引号防止 SQL 注入，并转义 LIKE 通配符以免影响相关性排序。
	lit := escapeSQLLiteral(keyword)
	like := escapeSQLLikePattern(keyword)
	err := query.Order(
		fmt.Sprintf("CASE WHEN title = '%s' THEN 0 WHEN title LIKE '%s%%' THEN 1 ELSE 2 END, rating DESC, created_at DESC",
			lit, like),
	).Offset((page - 1) * size).Limit(size).Find(&media).Error
	return media, total, err
}

// searchWithFTS 通过 FTS5 全文索引检索媒体（trigram 子串匹配，等价 %keyword%）。
func (r *MediaRepo) searchWithFTS(keyword string, page, size int, excludeLibraryIDs ...string) ([]model.Media, int64, error) {
	var media []model.Media
	var total int64

	query := r.db.Model(&model.Media{}).
		Select("media.*").
		Joins("JOIN media_fts ON media_fts.rowid = media.rowid").
		Where("media_fts MATCH ?", ftsPhrase(keyword))
	if len(excludeLibraryIDs) > 0 {
		query = query.Where("media.library_id NOT IN ?", excludeLibraryIDs)
	}
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("fts 计数失败: %w", err)
	}
	// 与 LIKE 路径保持一致的排序语义：标题精确匹配优先，其次评分/时间。
	lit := escapeSQLLiteral(keyword)
	like := escapeSQLLikePattern(keyword)
	err := query.Order(
		fmt.Sprintf("CASE WHEN media.title = '%s' THEN 0 WHEN media.title LIKE '%s%%' THEN 1 ELSE 2 END, media.rating DESC, media.created_at DESC",
			lit, like),
	).Offset((page - 1) * size).Limit(size).Find(&media).Error
	if err != nil {
		return nil, 0, fmt.Errorf("fts 查询失败: %w", err)
	}
	return media, total, nil
}

// escapeSQLLiteral 将字符串转义为安全的 SQL 字面量（SQLite：单引号翻倍）。
func escapeSQLLiteral(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

// escapeSQLLikePattern 转义 LIKE 通配符，使关键字被当作字面量进行前缀匹配。
func escapeSQLLikePattern(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return escapeSQLLiteral(s)
}

// SearchAdvancedParams 高级搜索参数
type SearchAdvancedParams struct {
	Keyword   string
	MediaType string
	YearMin   int
	YearMax   int
	MinRating float64
	SortBy    string
	SortOrder string
	Page      int
	Size      int
}

// SearchAdvanced 高级搜索 — 支持多条件组合筛选、排序
func (r *MediaRepo) SearchAdvanced(params SearchAdvancedParams, excludeLibraryIDs ...string) ([]model.Media, int64, error) {
	var media []model.Media
	var total int64

	query := r.db.Model(&model.Media{})

	if len(excludeLibraryIDs) > 0 {
		query = query.Where("library_id NOT IN ?", excludeLibraryIDs)
	}

	if params.Keyword != "" {
		// 改进：多字段搜索（标题、原始标题、标语、类型标签）
		query = query.Where(
			"title LIKE ? OR orig_title LIKE ? OR tagline LIKE ? OR genres LIKE ?",
			"%"+params.Keyword+"%", "%"+params.Keyword+"%", "%"+params.Keyword+"%", "%"+params.Keyword+"%",
		)
	}
	if params.MediaType != "" {
		query = query.Where("media_type = ?", params.MediaType)
	}
	if params.YearMin > 0 {
		query = query.Where("year >= ?", params.YearMin)
	}
	if params.YearMax > 0 {
		query = query.Where("year <= ?", params.YearMax)
	}
	if params.MinRating > 0 {
		query = query.Where("rating >= ?", params.MinRating)
	}

	query.Count(&total)

	sortField := "created_at"
	sortDir := "DESC"
	switch params.SortBy {
	case "title":
		sortField = "title"
	case "year":
		sortField = "year"
	case "rating":
		sortField = "rating"
	case "created_at":
		sortField = "created_at"
	}
	if params.SortOrder == "asc" {
		sortDir = "ASC"
	}

	page := params.Page
	size := params.Size
	if page <= 0 {
		page = 1
	}
	if size <= 0 || size > 100 {
		size = 20
	}

	err := query.Order(fmt.Sprintf("%s %s", sortField, sortDir)).
		Offset((page - 1) * size).Limit(size).Find(&media).Error

	return media, total, err
}

func (r *MediaRepo) DeleteByID(id string) error {
	return r.db.Unscoped().Delete(&model.Media{}, "id = ?", id).Error
}

func (r *MediaRepo) DeleteByLibraryID(libraryID string) error {
	return r.db.Unscoped().Where("library_id = ?", libraryID).Delete(&model.Media{}).Error
}

func (r *MediaRepo) CleanOrphanedByLibraryIDs(validLibraryIDs []string) (int64, error) {
	var result *gorm.DB
	if len(validLibraryIDs) == 0 {
		result = r.db.Unscoped().Where("1 = 1").Delete(&model.Media{})
	} else {
		result = r.db.Unscoped().Where("library_id NOT IN ?", validLibraryIDs).Delete(&model.Media{})
	}
	return result.RowsAffected, result.Error
}

func (r *MediaRepo) Update(media *model.Media) error {
	return r.db.Save(media).Error
}

func (r *MediaRepo) UpdateFilePath(id string, filePath string) error {
	return r.db.Model(&model.Media{}).Where("id = ?", id).Update("file_path", filePath).Error
}

func (r *MediaRepo) UpdateOrganizedFields(id string, fields map[string]any) error {
	if id == "" || len(fields) == 0 {
		return nil
	}
	return r.db.Model(&model.Media{}).Where("id = ?", id).Updates(fields).Error
}

func (r *MediaRepo) FindByIDs(ids []string) ([]model.Media, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var media []model.Media
	err := r.db.Where("id IN ?", ids).Find(&media).Error
	return media, err
}

func (r *MediaRepo) ListByGenres(genres []string, excludeIDs []string, limit int) ([]model.Media, error) {
	if len(genres) == 0 {
		return nil, nil
	}
	query := r.db.Model(&model.Media{})
	for i, genre := range genres {
		if i == 0 {
			query = query.Where("genres LIKE ?", "%"+genre+"%")
		} else {
			query = query.Or("genres LIKE ?", "%"+genre+"%")
		}
	}
	if len(excludeIDs) > 0 {
		query = query.Where("id NOT IN ?", excludeIDs)
	}
	var media []model.Media
	err := query.Order("rating DESC").Limit(limit).Find(&media).Error
	return media, err
}

// ListHighRated 获取高评分媒体（用于冷启动推荐的多样化内容）
func (r *MediaRepo) ListHighRated(limit int, minRating float64) ([]model.Media, error) {
	var media []model.Media
	err := r.db.Where("rating >= ?", minRating).
		Order("rating DESC, created_at DESC").
		Limit(limit).
		Find(&media).Error
	return media, err
}

func (r *MediaRepo) ListByLibraryID(libraryID string) ([]model.Media, error) {
	var media []model.Media
	err := r.db.Where("library_id = ?", libraryID).Find(&media).Error
	return media, err
}

// ListAllLocalVideos 返回全部本地视频（排除 STRM 远程流）的轻量记录，供批量任务遍历。
func (r *MediaRepo) ListAllLocalVideos() ([]model.Media, error) {
	var media []model.Media
	err := r.db.Select("id", "title", "file_path", "stream_url", "local_hl_status", "local_hl_duration").
		Where("(stream_url IS NULL OR stream_url = '')").Find(&media).Error
	return media, err
}

// ListPendingLocalHighlights 返回待生成/生成失败的本地视频（本地精彩片段增量候选）。
// 全库只读这两类，已生成影片不参与遍历。
func (r *MediaRepo) ListPendingLocalHighlights() ([]model.Media, error) {
	var media []model.Media
	err := r.db.Select("id", "title", "file_path", "stream_url",
		"local_hl_status", "local_hl_duration", "local_hl_failed_at", "local_hl_last_error").
		Where("local_hl_status IN (?, ?)", model.LocalHLStatusPending, model.LocalHLStatusFailed).
		Find(&media).Error
	return media, err
}

// CountLocalByParentDirs 统计各父目录（dir + "/" 前缀）下的本地视频数，用于增量
// 目录归属校验：目录内同时存在「待生成 + 已生成」影片时，仅按候选分组会漏检，须整目录计数。
func (r *MediaRepo) CountLocalByParentDirs(dirs []string) (map[string]int64, error) {
	result := make(map[string]int64, len(dirs))
	seen := make(map[string]bool, len(dirs))
	replacer := strings.NewReplacer(`%`, `\%`, `_`, `\_`)
	for _, dir := range dirs {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		escaped := replacer.Replace(filepath.ToSlash(dir))
		var n int64
		if err := r.db.Table("media").
			Where("(stream_url IS NULL OR stream_url = '')").
			Where("file_path LIKE ? ESCAPE '\\'", escaped+"/%").
			Count(&n).Error; err != nil {
			return nil, err
		}
		result[dir] = n
	}
	return result, nil
}

// MarkLocalHLGenerated 标记本地精彩片段生成成功并缓存探测时长。
func (r *MediaRepo) MarkLocalHLGenerated(mediaID string, duration float64) error {
	return r.db.Model(&model.Media{}).Where("id = ?", mediaID).Updates(map[string]interface{}{
		"local_hl_status":       model.LocalHLStatusGenerated,
		"local_hl_duration":     duration,
		"local_hl_generated_at": time.Now(),
		"local_hl_failed_at":    nil,
		"local_hl_last_error":   "",
	}).Error
}

// MarkLocalHLFailed 标记本地精彩片段生成失败。
func (r *MediaRepo) MarkLocalHLFailed(mediaID, errMsg string) error {
	return r.db.Model(&model.Media{}).Where("id = ?", mediaID).Updates(map[string]interface{}{
		"local_hl_status":     model.LocalHLStatusFailed,
		"local_hl_failed_at":  time.Now(),
		"local_hl_last_error": errMsg,
	}).Error
}

// MarkLocalHLPending 重置为待生成（清理产物后 / 校验发现产物缺失时）。
func (r *MediaRepo) MarkLocalHLPending(mediaID string) error {
	return r.db.Model(&model.Media{}).Where("id = ?", mediaID).Updates(map[string]interface{}{
		"local_hl_status":       model.LocalHLStatusPending,
		"local_hl_generated_at": nil,
		"local_hl_failed_at":    nil,
		"local_hl_last_error":   "",
	}).Error
}

// ResetLocalHLStatusByMediaIDs 批量把指定媒体的本地片段状态复位为 pending。
// 用于清空全库片段后同步复位状态：否则 DB 片段被删但状态仍是 generated，
// 影片既不算已生成、也进不了本地生成候选，形成谁都救不了的孤儿数据。
func (r *MediaRepo) ResetLocalHLStatusByMediaIDs(ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	result := r.db.Model(&model.Media{}).
		Where("id IN ?", ids).
		Updates(map[string]interface{}{
			"local_hl_status":       model.LocalHLStatusPending,
			"local_hl_generated_at": nil,
			"local_hl_failed_at":    nil,
			"local_hl_last_error":   "",
		})
	return result.RowsAffected, result.Error
}

// ListGeneratedLocalHLMedia 返回状态为 generated 的本地视频（用于启动生成前的自愈检查）。
// 只读取必要字段，不触发任何探测；由 service 侧做轻量侧车检查后再决定是否复位。
func (r *MediaRepo) ListGeneratedLocalHLMedia() ([]model.Media, error) {
	var media []model.Media
	err := r.db.Select("id", "title", "file_path", "stream_url", "local_hl_status", "local_hl_duration").
		Where("(stream_url IS NULL OR stream_url = '')").
		Where("local_hl_status = ?", model.LocalHLStatusGenerated).
		Find(&media).Error
	return media, err
}

// CacheLocalHLDuration 仅缓存探测时长（不改变生成状态）。用于未生成的影片预先缓存时长，
// 使后续增量扫描/列表无需重复 ffprobe。
func (r *MediaRepo) CacheLocalHLDuration(mediaID string, duration float64) error {
	return r.db.Model(&model.Media{}).Where("id = ?", mediaID).Update("local_hl_duration", duration).Error
}

// BackfillLocalHLStatus 本地精彩片段增量模式的状态回填（幂等，纯 SQL 不探测），
// 每次服务启动都会执行一次：
//   - 数据库已存在「manual」精彩片段记录 → generated（含把遗留 pending 升级回来，
//     修复「存量旧 source 回填成 pending、手动导入后状态未回归」的问题）
//   - 远程流 / .strm → skipped
//   - 其余仍无状态的本地视频 → pending
func (r *MediaRepo) BackfillLocalHLStatus() error {
	if err := r.db.Table("media").
		Where("local_hl_status IN (?, ?)", "", model.LocalHLStatusPending).
		Where("EXISTS (SELECT 1 FROM video_highlights vh WHERE vh.media_id = media.id AND vh.source = 'manual')").
		Updates(map[string]interface{}{"local_hl_status": model.LocalHLStatusGenerated}).Error; err != nil {
		return fmt.Errorf("回填本地片段状态(generated): %w", err)
	}
	if err := r.db.Table("media").
		Where("local_hl_status IN (?, ?)", "", model.LocalHLStatusPending).
		Where("(stream_url IS NOT NULL AND stream_url <> '')").
		Updates(map[string]interface{}{"local_hl_status": model.LocalHLStatusSkipped}).Error; err != nil {
		return fmt.Errorf("回填本地片段状态(skipped-stream): %w", err)
	}
	if err := r.db.Table("media").
		Where("local_hl_status IN (?, ?)", "", model.LocalHLStatusPending).
		Where("lower(file_path) LIKE '%.strm'").
		Updates(map[string]interface{}{"local_hl_status": model.LocalHLStatusSkipped}).Error; err != nil {
		return fmt.Errorf("回填本地片段状态(skipped-strm): %w", err)
	}
	if err := r.db.Table("media").
		Where("local_hl_status IS NULL OR local_hl_status = ''").
		Updates(map[string]interface{}{"local_hl_status": model.LocalHLStatusPending}).Error; err != nil {
		return fmt.Errorf("回填本地片段状态(pending): %w", err)
	}
	return nil
}

// ListAllImagePaths 返回所有媒体的海报/背景图路径（用于首帧缓存清理等批量收集）。
func (r *MediaRepo) ListAllImagePaths() ([]model.Media, error) {
	var media []model.Media
	err := r.db.Select("poster_path", "backdrop_path").Find(&media).Error
	return media, err
}

func (r *MediaRepo) ListBySeriesID(seriesID string) ([]model.Media, error) {
	var media []model.Media
	err := r.db.Where("series_id = ?", seriesID).
		Order("season_num ASC, episode_num ASC").Find(&media).Error
	return media, err
}

func (r *MediaRepo) ListBySeriesAndSeason(seriesID string, seasonNum int) ([]model.Media, error) {
	var media []model.Media
	err := r.db.Where("series_id = ? AND season_num = ?", seriesID, seasonNum).
		Order("episode_num ASC").Find(&media).Error
	return media, err
}

func (r *MediaRepo) RecentNonEpisode(limit int, excludeLibraryIDs ...string) ([]model.Media, error) {
	var media []model.Media
	query := r.db.Where("(series_id = '' OR series_id IS NULL) AND library_id != '' AND (media_type IS NULL OR media_type = '' OR media_type != 'episode')")
	if len(excludeLibraryIDs) > 0 {
		query = query.Where("library_id NOT IN ?", excludeLibraryIDs)
	}
	err := query.Order("created_at DESC").Limit(limit).Find(&media).Error
	return media, err
}

func (r *MediaRepo) RecentNonEpisodeAll(libraryID string, excludeLibraryIDs ...string) ([]model.Media, error) {
	var media []model.Media
	query := r.db.Where("(series_id = '' OR series_id IS NULL) AND library_id != '' AND (media_type IS NULL OR media_type = '' OR media_type != 'episode')")
	if libraryID != "" {
		query = query.Where("library_id = ?", libraryID)
	} else if len(excludeLibraryIDs) > 0 {
		query = query.Where("library_id NOT IN ?", excludeLibraryIDs)
	}
	err := query.Order("created_at DESC").Find(&media).Error
	return media, err
}

// RecentEpisodesAll 返回库内全部分集（含预加载的所属剧集，供海报/元数据回退）。
func (r *MediaRepo) RecentEpisodesAll(libraryID string, excludeLibraryIDs ...string) ([]model.Media, error) {
	var media []model.Media
	query := r.db.Preload("Series").Where("media_type = 'episode' AND library_id != ''")
	if libraryID != "" {
		query = query.Where("library_id = ?", libraryID)
	} else if len(excludeLibraryIDs) > 0 {
		query = query.Where("library_id NOT IN ?", excludeLibraryIDs)
	}
	err := query.Order("created_at DESC").Find(&media).Error
	return media, err
}

func (r *MediaRepo) ListNonEpisode(page, size int, libraryID string, excludeLibraryIDs ...string) ([]model.Media, int64, error) {
	var media []model.Media
	var total int64

	query := r.db.Model(&model.Media{}).Where("(series_id = '' OR series_id IS NULL) AND library_id != ''")
	if libraryID != "" {
		query = query.Where("library_id = ?", libraryID)
	} else if len(excludeLibraryIDs) > 0 {
		query = query.Where("library_id NOT IN ?", excludeLibraryIDs)
	}

	query.Count(&total)
	err := query.Order("created_at DESC").Offset((page - 1) * size).Limit(size).Find(&media).Error
	return media, total, err
}

func (r *MediaRepo) CleanGhostMedia() (int64, error) {
	result := r.db.Unscoped().Where("library_id = '' OR library_id IS NULL").Delete(&model.Media{})
	return result.RowsAffected, result.Error
}

func (r *MediaRepo) CountNonEpisodeByLibrary(libraryID string) (int64, error) {
	var count int64
	query := r.db.Model(&model.Media{}).Where("(series_id = '' OR series_id IS NULL) AND library_id != ''")
	if libraryID != "" {
		query = query.Where("library_id = ?", libraryID)
	}
	err := query.Count(&count).Error
	return count, err
}

func (r *MediaRepo) CountNonEpisode(libraryID string) (int64, error) {
	var count int64
	query := r.db.Model(&model.Media{}).Where("(series_id = '' OR series_id IS NULL) AND library_id != '' AND (media_type IS NULL OR media_type = '' OR media_type != 'episode')")
	if libraryID != "" {
		query = query.Where("library_id = ?", libraryID)
	}
	err := query.Count(&count).Error
	return count, err
}

// ==================== MediaRepo 扩展方法（文件管理） ====================

func (r *MediaRepo) ListFilesAdvanced(page, size int, libraryID, mediaType, keyword, sortBy, sortOrder string, scrapedOnly *bool) ([]model.Media, int64, error) {
	var media []model.Media
	var total int64

	query := r.db.Model(&model.Media{})

	if libraryID != "" {
		query = query.Where("library_id = ?", libraryID)
	}
	if mediaType != "" {
		query = query.Where("media_type = ?", mediaType)
	}
	if keyword != "" {
		query = query.Where("title LIKE ? OR orig_title LIKE ? OR file_path LIKE ?",
			"%"+keyword+"%", "%"+keyword+"%", "%"+keyword+"%")
	}
	if scrapedOnly != nil {
		if *scrapedOnly {
			// 统一口径：scrape_status 为 scraped/partial/manual 即认为已刮削
			query = query.Where("scrape_status IN (?)", []string{"scraped", "partial", "manual"})
		} else {
			query = query.Where("scrape_status IS NULL OR scrape_status = '' OR scrape_status IN (?)", []string{"pending", "failed"})
		}
	}

	query.Count(&total)

	sortField := "created_at"
	sortDir := "DESC"
	switch sortBy {
	case "title":
		sortField = "title"
	case "year":
		sortField = "year"
	case "rating":
		sortField = "rating"
	case "file_size":
		sortField = "file_size"
	case "created_at":
		sortField = "created_at"
	case "updated_at":
		sortField = "updated_at"
	}
	if sortOrder == "asc" {
		sortDir = "ASC"
	}

	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}

	err := query.Order(fmt.Sprintf("%s %s", sortField, sortDir)).
		Offset((page - 1) * size).Limit(size).Find(&media).Error
	return media, total, err
}

func (r *MediaRepo) CountByMediaType(mediaType string) (int64, error) {
	var count int64
	err := r.db.Model(&model.Media{}).Where("media_type = ?", mediaType).Count(&count).Error
	return count, err
}

// CountScraped 统一以 scrape_status 为准：已刮削 = scraped / partial / manual
func (r *MediaRepo) CountScraped() (int64, error) {
	var count int64
	err := r.db.Model(&model.Media{}).
		Where("scrape_status IN (?)", []string{"scraped", "partial", "manual"}).
		Count(&count).Error
	return count, err
}

// CountByScrapeStatus 按刮削状态分别计数（传入 libraryID 和 folderPath 实现作用域化）
// folderPath 为空时不限制目录；libraryID 为空时不限制媒体库
func (r *MediaRepo) CountByScrapeStatus(libraryID, folderPath string) (map[string]int64, error) {
	result := make(map[string]int64)
	query := r.db.Model(&model.Media{})
	if libraryID != "" {
		query = query.Where("library_id = ?", libraryID)
	}
	if folderPath != "" {
		normalized := strings.ReplaceAll(folderPath, "\\", "/")
		if !strings.HasSuffix(normalized, "/") {
			normalized += "/"
		}
		query = query.Where("REPLACE(file_path, '\\', '/') LIKE ?", normalized+"%")
	}

	rows, err := query.Select("COALESCE(NULLIF(scrape_status, ''), 'pending') as st, COUNT(*) as cnt").
		Group("st").Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var st string
		var cnt int64
		if err := rows.Scan(&st, &cnt); err != nil {
			continue
		}
		result[st] = cnt
	}
	return result, nil
}

// RepairScrapeStatusForCompleted 幂等修复存量数据：
// 对那些 overview 与 poster_path 均已齐全、但 scrape_status 仍处于 pending / 空 的 media 行，
// 直接置为 scraped。常见于剧集（episode）通过 syncSeriesToEpisodes 补齐元数据但
// 历史版本未回写状态字段的场景。
//
// 不影响 manual / failed / partial / scraped 行；不影响仍缺字段的行；可重复调用。
// 返回修复的行数（用于日志）。
func (r *MediaRepo) RepairScrapeStatusForCompleted() (int64, error) {
	res := r.db.Model(&model.Media{}).
		Where("(scrape_status IS NULL OR scrape_status = '' OR scrape_status = 'pending')").
		Where("overview IS NOT NULL AND TRIM(overview) <> ''").
		Where("poster_path IS NOT NULL AND TRIM(poster_path) <> ''").
		Updates(map[string]interface{}{
			"scrape_status": "scraped",
		})
	return res.RowsAffected, res.Error
}

// CountByScopeAndType 在指定作用域下按媒体类型计数（movie/episode 等）
func (r *MediaRepo) CountByScopeAndType(libraryID, folderPath, mediaType string) (int64, error) {
	var count int64
	query := r.db.Model(&model.Media{})
	if libraryID != "" {
		query = query.Where("library_id = ?", libraryID)
	}
	if folderPath != "" {
		normalized := strings.ReplaceAll(folderPath, "\\", "/")
		if !strings.HasSuffix(normalized, "/") {
			normalized += "/"
		}
		query = query.Where("REPLACE(file_path, '\\', '/') LIKE ?", normalized+"%")
	}
	if mediaType != "" {
		query = query.Where("media_type = ?", mediaType)
	}
	err := query.Count(&count).Error
	return count, err
}

// CountByScope 在指定作用域下统计总数
func (r *MediaRepo) CountByScope(libraryID, folderPath string) (int64, error) {
	var count int64
	query := r.db.Model(&model.Media{})
	if libraryID != "" {
		query = query.Where("library_id = ?", libraryID)
	}
	if folderPath != "" {
		normalized := strings.ReplaceAll(folderPath, "\\", "/")
		if !strings.HasSuffix(normalized, "/") {
			normalized += "/"
		}
		query = query.Where("REPLACE(file_path, '\\', '/') LIKE ?", normalized+"%")
	}
	err := query.Count(&count).Error
	return count, err
}

// SumFileSizeByScope 作用域化的总文件大小
func (r *MediaRepo) SumFileSizeByScope(libraryID, folderPath string) (int64, error) {
	var total int64
	query := r.db.Model(&model.Media{})
	if libraryID != "" {
		query = query.Where("library_id = ?", libraryID)
	}
	if folderPath != "" {
		normalized := strings.ReplaceAll(folderPath, "\\", "/")
		if !strings.HasSuffix(normalized, "/") {
			normalized += "/"
		}
		query = query.Where("REPLACE(file_path, '\\', '/') LIKE ?", normalized+"%")
	}
	err := query.Select("COALESCE(SUM(file_size), 0)").Scan(&total).Error
	return total, err
}

// CountRecentImportsByScope 作用域化的近 N 天导入数
func (r *MediaRepo) CountRecentImportsByScope(days int, libraryID, folderPath string) (int64, error) {
	var count int64
	query := r.db.Model(&model.Media{}).
		Where("created_at >= datetime('now', ?)", fmt.Sprintf("-%d days", days))
	if libraryID != "" {
		query = query.Where("library_id = ?", libraryID)
	}
	if folderPath != "" {
		normalized := strings.ReplaceAll(folderPath, "\\", "/")
		if !strings.HasSuffix(normalized, "/") {
			normalized += "/"
		}
		query = query.Where("REPLACE(file_path, '\\', '/') LIKE ?", normalized+"%")
	}
	err := query.Count(&count).Error
	return count, err
}

func (r *MediaRepo) SumFileSize() (int64, error) {
	var total int64
	err := r.db.Model(&model.Media{}).Select("COALESCE(SUM(file_size), 0)").Scan(&total).Error
	return total, err
}

func (r *MediaRepo) CountRecentImports(days int) (int64, error) {
	var count int64
	err := r.db.Model(&model.Media{}).
		Where("created_at >= datetime('now', ?)", fmt.Sprintf("-%d days", days)).
		Count(&count).Error
	return count, err
}

func (r *MediaRepo) ListByMediaType(mediaType string) ([]model.Media, error) {
	var media []model.Media
	err := r.db.Where("media_type = ?", mediaType).Find(&media).Error
	return media, err
}

func (r *MediaRepo) BatchUpdateMediaType(ids []string, mediaType string) (int64, error) {
	result := r.db.Model(&model.Media{}).Where("id IN ?", ids).Update("media_type", mediaType)
	return result.RowsAffected, result.Error
}

// GetAllFilePaths 获取所有媒体文件路径（用于构建文件夹树）
func (r *MediaRepo) GetAllFilePaths(libraryID string) ([]string, error) {
	var paths []string
	query := r.db.Model(&model.Media{}).Select("file_path")
	if libraryID != "" {
		query = query.Where("library_id = ?", libraryID)
	}
	err := query.Pluck("file_path", &paths).Error
	return paths, err
}

// ListByFolderPath 按文件夹路径查询文件（精确匹配目录，不递归子目录）
func (r *MediaRepo) ListByFolderPath(folderPath string, page, size int, libraryID, mediaType, keyword, sortBy, sortOrder string, scrapedOnly *bool) ([]model.Media, int64, error) {
	var media []model.Media
	var total int64

	query := r.db.Model(&model.Media{})

	// 使用 LIKE 匹配指定目录下的直接子文件（不含子目录中的文件）
	// folderPath 末尾需要加分隔符
	// SQLite 中使用 file_path LIKE 'folder/%' AND file_path NOT LIKE 'folder/%/%'
	if folderPath != "" {
		// 标准化路径分隔符
		normalizedPath := strings.ReplaceAll(folderPath, "\\", "/")
		if !strings.HasSuffix(normalizedPath, "/") {
			normalizedPath += "/"
		}
		query = query.Where(
			"(REPLACE(file_path, '\\', '/') LIKE ? AND REPLACE(file_path, '\\', '/') NOT LIKE ?)",
			normalizedPath+"%",
			normalizedPath+"%/%",
		)
	}

	if libraryID != "" {
		query = query.Where("library_id = ?", libraryID)
	}
	if mediaType != "" {
		query = query.Where("media_type = ?", mediaType)
	}
	if keyword != "" {
		query = query.Where("title LIKE ? OR orig_title LIKE ? OR file_path LIKE ?",
			"%"+keyword+"%", "%"+keyword+"%", "%"+keyword+"%")
	}
	if scrapedOnly != nil {
		if *scrapedOnly {
			query = query.Where("scrape_status IN (?)", []string{"scraped", "partial", "manual"})
		} else {
			query = query.Where("scrape_status IS NULL OR scrape_status = '' OR scrape_status IN (?)", []string{"pending", "failed"})
		}
	}

	query.Count(&total)

	sortField := "created_at"
	sortDir := "DESC"
	switch sortBy {
	case "title":
		sortField = "title"
	case "year":
		sortField = "year"
	case "rating":
		sortField = "rating"
	case "file_size":
		sortField = "file_size"
	case "created_at":
		sortField = "created_at"
	case "updated_at":
		sortField = "updated_at"
	}
	if sortOrder == "asc" {
		sortDir = "ASC"
	}

	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 20
	}

	err := query.Order(fmt.Sprintf("%s %s", sortField, sortDir)).
		Offset((page - 1) * size).Limit(size).Find(&media).Error
	return media, total, err
}

// UpdateFilePathPrefix 批量更新文件路径前缀（用于文件夹重命名）
func (r *MediaRepo) UpdateFilePathPrefix(oldPrefix, newPrefix string) error {
	return r.db.Exec(
		"UPDATE media SET file_path = ? || SUBSTR(REPLACE(file_path, '\\', '/'), LENGTH(?) + 1) WHERE REPLACE(file_path, '\\', '/') LIKE ?",
		newPrefix, oldPrefix, oldPrefix+"%",
	).Error
}

// DeleteByPathPrefix 删除指定路径前缀下的所有文件记录
func (r *MediaRepo) DeleteByPathPrefix(pathPrefix string) error {
	return r.db.Where("REPLACE(file_path, '\\', '/') LIKE ?", pathPrefix+"%").Delete(&model.Media{}).Error
}

// ==================== P2/P3: 性能优化方法 ====================

// GetAllFilePathsByLibrary 获取指定媒体库的所有文件路径集合（用于内存查重，避免 N+1 查询）
func (r *MediaRepo) GetAllFilePathsByLibrary(libraryID string) (map[string]bool, error) {
	var paths []string
	err := r.db.Model(&model.Media{}).Where("library_id = ?", libraryID).Pluck("file_path", &paths).Error
	if err != nil {
		return nil, err
	}
	pathSet := make(map[string]bool, len(paths))
	for _, p := range paths {
		pathSet[p] = true
	}
	return pathSet, nil
}

// BatchCreate 批量创建媒体记录（减少 SQLite 写锁竞争，每批 100 条）
func (r *MediaRepo) BatchCreate(mediaList []*model.Media) error {
	if len(mediaList) == 0 {
		return nil
	}
	return r.db.CreateInBatches(mediaList, 100).Error
}

// UpdateFields 仅更新指定字段（减少写锁争用，提高 SQLite 并发性能）
func (r *MediaRepo) UpdateFields(id string, fields map[string]interface{}) error {
	return r.db.Model(&model.Media{}).Where("id = ?", id).Updates(fields).Error
}

// ListNeedScrape 获取需要刮削的媒体列表
// 规则：
//   - 排除 manual（用户手动锁定）
//   - 排除 scraped（已完整刮削）
//   - partial（部分成功，海报/overview 缺失）允许重试，但 1 小时内不重复
//   - failed 按 skipRecentFailedDays 节流
//   - pending 或无状态：直接需要刮削
func (r *MediaRepo) ListNeedScrape(libraryID string, skipRecentFailedDays int) ([]model.Media, error) {
	var media []model.Media
	query := r.db.Model(&model.Media{}).Where(
		"scrape_status IS NULL OR scrape_status = '' OR scrape_status IN (?)",
		[]string{"pending", "failed", "partial"},
	)
	if libraryID != "" {
		query = query.Where("library_id = ?", libraryID)
	}
	// 跳过最近 N 天内已失败的记录（避免重复无效请求）
	if skipRecentFailedDays > 0 {
		query = query.Where(
			"NOT (scrape_status = 'failed' AND last_scrape_at IS NOT NULL AND last_scrape_at >= datetime('now', ?))",
			fmt.Sprintf("-%d days", skipRecentFailedDays),
		)
	}
	// partial 节流：最近 1 小时不重试（避免图片 CDN 短时抖动反复请求）
	query = query.Where(
		"NOT (scrape_status = 'partial' AND last_scrape_at IS NOT NULL AND last_scrape_at >= datetime('now', '-1 hours'))",
	)
	err := query.Order("created_at DESC").Find(&media).Error
	return media, err
}

// DeleteRelatedDataByMediaIDs 批量删除引用指定媒体 ID 的所有关联数据。
// 在媒体记录被删除（扫描发现磁盘文件已移除 / 手动删除 / 文件监听即时删除）时调用，
// 同步清除观看历史、收藏、弹幕、评论、播放统计、章节、精彩片段等衍生信息，
// 避免"视频文件已删但刮削/播放痕迹仍在"的残留问题。
// 可选模块的表在 Lite 档可能未创建（弹幕/转码/预处理等），会自动跳过。
func (r *MediaRepo) DeleteRelatedDataByMediaIDs(mediaIDs []string) (int64, error) {
	if len(mediaIDs) == 0 {
		return 0, nil
	}

	// 必清理的核心表（Lite 档保证存在）
	coreTables := []any{
		&model.WatchHistory{},
		&model.Favorite{},
		&model.WatchLater{},
		&model.PlaylistItem{},
		&model.Bookmark{},
		&model.Comment{},
		&model.ContentRating{},
		&model.PlaybackStats{},
		&model.MediaPerson{},
		&model.VideoChapter{},
		&model.VideoHighlight{},
		&model.AIAnalysisTask{},
		&model.CoverCandidate{},
	}
	// 可选模块表（不存在时跳过）
	optionalTables := []any{
		&model.DanmakuComment{},
		&model.TranscodeTask{},
		&model.PreprocessTask{},
		&model.SubtitlePreprocessTask{},
	}

	var total int64
	var firstErr error
	for _, table := range append(coreTables, optionalTables...) {
		if !r.db.Migrator().HasTable(table) {
			continue
		}
		result := r.db.Unscoped().Where("media_id IN ?", mediaIDs).Delete(table)
		if result.Error != nil {
			if firstErr == nil {
				firstErr = result.Error
			}
			continue
		}
		total += result.RowsAffected
	}
	return total, firstErr
}
