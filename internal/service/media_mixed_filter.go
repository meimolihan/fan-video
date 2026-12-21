package service

import (
	"sort"
	"strings"
	"time"

	"github.com/fan-video/fan-video/internal/model"
	"github.com/fan-video/fan-video/internal/repository"
)

// MixedListFilter 描述电影与剧集合集混合列表的稳定筛选和排序条件。
// 默认值与历史 ListMixed 行为一致：全部类型、按新增时间倒序。
type MixedListFilter struct {
	LibraryID   string
	ContentType string
	Query       string
	YearFrom    int
	YearTo      int
	Sort        string
	Order       string
	// IncludeEpisodes 为 true 时，「全部」类型将剧集展平为逐个分集条目
	//（电影 + 全部分集视频）；「电影」「剧集」标签行为不变。
	IncludeEpisodes bool
}

func (f MixedListFilter) normalized() MixedListFilter {
	f.LibraryID = strings.TrimSpace(f.LibraryID)
	f.ContentType = strings.ToLower(strings.TrimSpace(f.ContentType))
	switch f.ContentType {
	case "movie", "series":
	default:
		f.ContentType = "all"
	}
	f.Query = strings.TrimSpace(f.Query)
	f.Sort = strings.ToLower(strings.TrimSpace(f.Sort))
	switch f.Sort {
	case "title", "year", "rating":
	default:
		f.Sort = "added"
	}
	f.Order = strings.ToLower(strings.TrimSpace(f.Order))
	if f.Order != "asc" {
		f.Order = "desc"
	}
	if f.YearFrom < 0 {
		f.YearFrom = 0
	}
	if f.YearTo < 0 {
		f.YearTo = 0
	}
	if f.YearFrom > 0 && f.YearTo > 0 && f.YearFrom > f.YearTo {
		f.YearFrom, f.YearTo = f.YearTo, f.YearFrom
	}
	return f
}

// libraryExclusion 当未指定媒体库时，返回需排除的隐藏媒体库 ID；指定了媒体库时不进行排除
// （便于管理员在隐藏后仍能通过 URL 直接访问该库）。
func (s *MediaService) libraryExclusion(libraryID string) []string {
	if libraryID != "" {
		return nil
	}
	return s.hiddenLibraryIDs()
}

// ListMixedFiltered 返回服务端稳定分页的混合媒体列表。
// 筛选和排序必须在分页前执行，否则客户端翻页时会出现重复、漏项或空页。
//
// 性能改造：movie / episode 的过滤、排序、分页全部下推到 SQLite（见 repository.ListMixedPage），
// 只有当前页的 (类型, ID) 引用跨越 DB 边界再回填详情；不再把全部分集/电影拉进 Go 内存。
// series 因同名去重依赖 Go 正则无法下推，仍在 Go 层去重 + 过滤，但 series 表行数远小于分集表。
func (s *MediaService) ListMixedFiltered(page, size int, rawFilter MixedListFilter) (*MixedListResult, error) {
	filter := rawFilter.normalized()
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 2000 {
		size = 20
	}

	// 1. series 维度：全量去重 + 过滤（依赖 Go 正则，无法下推 SQL）。
	//    去重只改 SeasonCount/EpisodeCount/UpdatedAt，不影响排序/过滤字段，
	//    因此把保留的 ID 交给 SQL 投影排序，结果与内存排序一致。
	seriesList, err := s.seriesRepo.ListAll(filter.LibraryID, s.libraryExclusion(filter.LibraryID)...)
	if err != nil {
		return nil, err
	}
	seriesList = deduplicateSeriesByTitle(seriesList)
	seriesItems := make([]MixedItem, 0, len(seriesList))
	for i := range seriesList {
		seriesItems = append(seriesItems, MixedItem{Type: "series", Series: &seriesList[i]})
	}
	filteredSeries := applyMixedListFilter(seriesItems, filter)
	seriesCount := len(filteredSeries)
	seriesIDs := make([]string, 0, len(filteredSeries))
	seriesByID := make(map[string]*model.Series, len(filteredSeries))
	for _, item := range filteredSeries {
		seriesIDs = append(seriesIDs, item.Series.ID)
		seriesByID[item.Series.ID] = item.Series
	}

	// 2. movie / episode 维度：过滤 + 排序 + 分页下推 SQL，只取当前页引用。
	pageResult, err := s.mediaRepo.ListMixedPage(repository.MixedPageQuery{
		LibraryID:       filter.LibraryID,
		ExcludeIDs:      s.libraryExclusion(filter.LibraryID),
		ContentType:     filter.ContentType,
		Query:           filter.Query,
		YearFrom:        filter.YearFrom,
		YearTo:          filter.YearTo,
		Sort:            filter.Sort,
		Order:           filter.Order,
		IncludeEpisodes: filter.IncludeEpisodes,
		SeriesIDs:       seriesIDs,
		Page:            page,
		Size:            size,
	})
	if err != nil {
		return nil, err
	}

	// 3. 按引用顺序回填详情：series 用内存去重后的对象（含合并统计），
	//    movie/episode 按 ID 批量查库（含所属剧集预加载，供海报/元数据回退）。
	mediaIDs := make([]string, 0, len(pageResult.Refs))
	for _, ref := range pageResult.Refs {
		if ref.Type != "series" {
			mediaIDs = append(mediaIDs, ref.ID)
		}
	}
	medias, err := s.mediaRepo.GetMixedMediaByIDs(mediaIDs)
	if err != nil {
		return nil, err
	}
	mediaByID := make(map[string]*model.Media, len(medias))
	for i := range medias {
		mediaByID[medias[i].ID] = &medias[i]
	}

	items := make([]MixedItem, 0, len(pageResult.Refs))
	for _, ref := range pageResult.Refs {
		switch ref.Type {
		case "series":
			if ser := seriesByID[ref.ID]; ser != nil {
				items = append(items, MixedItem{Type: "series", Series: ser})
			}
		case "movie", "episode":
			if media := mediaByID[ref.ID]; media != nil {
				items = append(items, MixedItem{Type: ref.Type, Media: media})
			}
		}
	}

	return &MixedListResult{
		Items:       items,
		Total:       pageResult.Total,
		MovieCount:  pageResult.MovieCount,
		SeriesCount: seriesCount,
	}, nil
}

func applyMixedListFilter(items []MixedItem, rawFilter MixedListFilter) []MixedItem {
	filter := rawFilter.normalized()
	filtered := make([]MixedItem, 0, len(items))
	for _, item := range items {
		if !mixedItemMatches(item, filter) {
			continue
		}
		filtered = append(filtered, item)
	}
	sortMixedItemsWithFilter(filtered, filter)
	return filtered
}

func mixedItemMatches(item MixedItem, filter MixedListFilter) bool {
	if filter.ContentType != "all" && item.Type != filter.ContentType {
		return false
	}
	year := mixedItemYear(item)
	if filter.YearFrom > 0 && year < filter.YearFrom {
		return false
	}
	if filter.YearTo > 0 && year > filter.YearTo {
		return false
	}
	if filter.Query != "" {
		searchable := mixedItemTitle(item) + " " + mixedItemOriginalTitle(item)
		// 分集额外匹配所属剧名，便于按剧名搜到具体某一集。
		if item.Type == "episode" && item.Media != nil && item.Media.Series != nil {
			searchable += " " + item.Media.Series.Title
		}
		if !containsFold(searchable, filter.Query) {
			return false
		}
	}
	return true
}

func sortMixedItemsWithFilter(items []MixedItem, filter MixedListFilter) {
	descending := filter.Order == "desc"
	sort.SliceStable(items, func(i, j int) bool {
		comparison := compareMixedItems(items[i], items[j], filter.Sort)
		if comparison == 0 {
			comparison = strings.Compare(
				strings.ToLower(mixedItemTitle(items[i])),
				strings.ToLower(mixedItemTitle(items[j])),
			)
		}
		if descending {
			return comparison > 0
		}
		return comparison < 0
	})
}

func compareMixedItems(left, right MixedItem, sortBy string) int {
	switch sortBy {
	case "title":
		return strings.Compare(
			strings.ToLower(mixedItemTitle(left)),
			strings.ToLower(mixedItemTitle(right)),
		)
	case "year":
		return compareInt(mixedItemYear(left), mixedItemYear(right))
	case "rating":
		return compareFloat(mixedItemRating(left), mixedItemRating(right))
	default:
		return compareTime(mixedItemCreatedAt(left), mixedItemCreatedAt(right))
	}
}

func countMixedItemTypes(items []MixedItem) (movieCount, seriesCount int) {
	for _, item := range items {
		switch item.Type {
		case "movie":
			movieCount++
		case "series":
			seriesCount++
		}
	}
	return movieCount, seriesCount
}

func mixedItemTitle(item MixedItem) string {
	if item.Media != nil {
		return item.Media.Title
	}
	if item.Series != nil {
		return item.Series.Title
	}
	return ""
}

func mixedItemOriginalTitle(item MixedItem) string {
	if item.Media != nil {
		if item.Media.OrigTitle != "" || item.Type != "episode" {
			return item.Media.OrigTitle
		}
		if item.Media.Series != nil {
			return item.Media.Series.OrigTitle
		}
		return ""
	}
	if item.Series != nil {
		return item.Series.OrigTitle
	}
	return ""
}

func mixedItemYear(item MixedItem) int {
	if item.Media != nil {
		if item.Media.Year > 0 || item.Type != "episode" {
			return item.Media.Year
		}
		if item.Media.Series != nil {
			return item.Media.Series.Year
		}
		return 0
	}
	if item.Series != nil {
		return item.Series.Year
	}
	return 0
}

func mixedItemRating(item MixedItem) float64 {
	if item.Media != nil {
		if item.Media.Rating > 0 || item.Type != "episode" {
			return item.Media.Rating
		}
		if item.Media.Series != nil {
			return item.Media.Series.Rating
		}
		return 0
	}
	if item.Series != nil {
		return item.Series.Rating
	}
	return 0
}

func mixedItemCreatedAt(item MixedItem) time.Time {
	if item.Media != nil {
		return item.Media.CreatedAt
	}
	if item.Series != nil {
		return item.Series.CreatedAt
	}
	return time.Time{}
}

func containsFold(value, query string) bool {
	return strings.Contains(strings.ToLower(value), strings.ToLower(query))
}

func compareInt(left, right int) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	default:
		return 0
	}
}

func compareFloat(left, right float64) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	default:
		return 0
	}
}

func compareTime(left, right time.Time) int {
	switch {
	case left.Before(right):
		return -1
	case left.After(right):
		return 1
	default:
		return 0
	}
}

var _ = model.Media{}
