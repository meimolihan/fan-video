package service

import (
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fan-video/fan-video/internal/model"
	"github.com/fan-video/fan-video/internal/repository"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// ==================== 服务端分页一致性回归测试 ====================
//
// 用同一内存 SQLite 数据集，把「旧内存分页算法」作为 reference 实现，
// 与新的 SQL 服务端分页（ListMixedFiltered）逐项比对，确保改造无行为差异。
// 覆盖：排序字段/方向、类型过滤、关键词、年份区间、分集展平、分页边界、同名剧集去重。

// legacyListMixedFiltered 是改造前的内存分页实现，作为一致性基准保留在测试中。
func legacyListMixedFiltered(
	mediaRepo *repository.MediaRepo,
	seriesRepo *repository.SeriesRepo,
	excludes []string,
	page, size int, rawFilter MixedListFilter,
) (*MixedListResult, error) {
	filter := rawFilter.normalized()
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 2000 {
		size = 20
	}
	movies, err := mediaRepo.RecentNonEpisodeAll(filter.LibraryID, excludes...)
	if err != nil {
		return nil, err
	}
	seriesList, err := seriesRepo.ListAll(filter.LibraryID, excludes...)
	if err != nil {
		return nil, err
	}
	seriesList = deduplicateSeriesByTitle(seriesList)

	movieItems := make([]MixedItem, 0, len(movies))
	for i := range movies {
		movieItems = append(movieItems, MixedItem{Type: "movie", Media: &movies[i]})
	}
	seriesItems := make([]MixedItem, 0, len(seriesList))
	for i := range seriesList {
		seriesItems = append(seriesItems, MixedItem{Type: "series", Series: &seriesList[i]})
	}
	var episodeItems []MixedItem
	if filter.IncludeEpisodes {
		episodes, err := mediaRepo.RecentEpisodesAll(filter.LibraryID, excludes...)
		if err != nil {
			return nil, err
		}
		episodeItems = make([]MixedItem, 0, len(episodes))
		for i := range episodes {
			episodeItems = append(episodeItems, MixedItem{Type: "episode", Media: &episodes[i]})
		}
	}
	movieItems = applyMixedListFilter(movieItems, filter)
	seriesItems = applyMixedListFilter(seriesItems, filter)
	if episodeItems != nil {
		episodeItems = applyMixedListFilter(episodeItems, filter)
	}
	items := make([]MixedItem, 0, len(movieItems)+len(seriesItems)+len(episodeItems))
	switch {
	case filter.ContentType == "movie":
		items = append(items, movieItems...)
	case filter.ContentType == "series":
		items = append(items, seriesItems...)
	case filter.IncludeEpisodes:
		items = append(items, movieItems...)
		items = append(items, episodeItems...)
	default:
		items = append(items, movieItems...)
		items = append(items, seriesItems...)
	}
	total := int64(len(items))
	start := (page - 1) * size
	if start >= len(items) {
		return &MixedListResult{Items: []MixedItem{}, Total: total, MovieCount: len(movieItems), SeriesCount: len(seriesItems)}, nil
	}
	end := start + size
	if end > len(items) {
		end = len(items)
	}
	return &MixedListResult{Items: items[start:end], Total: total, MovieCount: len(movieItems), SeriesCount: len(seriesItems)}, nil
}

// mixedItemKey 生成用于逐项比对的类型+ID 键。
func mixedItemKey(item MixedItem) string {
	switch {
	case item.Media != nil:
		return item.Type + ":" + item.Media.ID
	case item.Series != nil:
		return item.Type + ":" + item.Series.ID
	default:
		return "?:?"
	}
}

func newMixedPageTestEnv(t testing.TB) (*MediaService, *repository.MediaRepo, *repository.SeriesRepo) {
	t.Helper()
	dbName := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dbName), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Library{}, &model.Media{}, &model.Series{}))
	repos := repository.NewRepositories(db)

	lib := model.Library{ID: "lib-1", Name: "测试库", Path: "/t", Type: "mixed"}
	require.NoError(t, repos.Library.Create(&lib))

	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	at := func(days int) time.Time { return base.AddDate(0, 0, days) }

	// 电影：不同 created_at / year / rating / 标题大小写，覆盖各排序与 tiebreak。
	movies := []model.Media{
		{ID: "m-a", LibraryID: "lib-1", Title: "Alpha Movie", OrigTitle: "Alpha Original", Year: 2021, Rating: 7.5, MediaType: "movie", FilePath: "/t/a.mkv", CreatedAt: at(10)},
		{ID: "m-b", LibraryID: "lib-1", Title: "beta movie", OrigTitle: "", Year: 2023, Rating: 9.0, MediaType: "movie", FilePath: "/t/b.mkv", CreatedAt: at(5)},
		{ID: "m-c", LibraryID: "lib-1", Title: "Gamma", OrigTitle: "ガンマ", Year: 2022, Rating: 8.0, MediaType: "movie", FilePath: "/t/c.mkv", CreatedAt: at(20)},
		{ID: "m-d", LibraryID: "lib-1", Title: "delta", OrigTitle: "Delta Orig", Year: 2020, Rating: 6.5, MediaType: "movie", FilePath: "/t/d.mkv", CreatedAt: at(1)},
	}
	for _, m := range movies {
		require.NoError(t, repos.Media.Create(&m))
	}

	// 剧集：s-1 / s-2 普通；s-3 与 s-4 同名（去掉季号后相同），触发去重合并。
	seriesList := []model.Series{
		{ID: "s-1", LibraryID: "lib-1", Title: "城市故事 S1", OrigTitle: "City Story", Year: 2018, Rating: 9.1, EpisodeCount: 10, SeasonCount: 1, FolderPath: "/t/s1", CreatedAt: at(15)},
		{ID: "s-2", LibraryID: "lib-1", Title: "海湾风云", OrigTitle: "Bay Winds", Year: 2019, Rating: 8.2, EpisodeCount: 8, SeasonCount: 1, FolderPath: "/t/s2", CreatedAt: at(3)},
		{ID: "s-3", LibraryID: "lib-1", Title: "双子星 第一季", OrigTitle: "Gemini", Year: 2020, Rating: 7.0, Overview: "简介", EpisodeCount: 12, SeasonCount: 1, FolderPath: "/t/s3", CreatedAt: at(18)},
		{ID: "s-4", LibraryID: "lib-1", Title: "双子星 第二季", OrigTitle: "Gemini II", Year: 2021, Rating: 7.4, PosterPath: "/p.jpg", EpisodeCount: 6, SeasonCount: 1, FolderPath: "/t/s4", CreatedAt: at(12)},
	}
	for _, s := range seriesList {
		require.NoError(t, repos.Series.Create(&s))
	}

	// 分集：部分 year/rating 为 0，回退到所属剧集；标题为集数，剧名在搜索中命中。
	episodes := []model.Media{
		{ID: "e-1", LibraryID: "lib-1", Title: "E01", MediaType: "episode", SeriesID: "s-1", Year: 0, Rating: 0, FilePath: "/t/e1.mkv", CreatedAt: at(14)},
		{ID: "e-2", LibraryID: "lib-1", Title: "E02", MediaType: "episode", SeriesID: "s-1", Year: 0, Rating: 0, FilePath: "/t/e2.mkv", CreatedAt: at(13)},
		{ID: "e-3", LibraryID: "lib-1", Title: "E01", MediaType: "episode", SeriesID: "s-2", Year: 2024, Rating: 8.8, FilePath: "/t/e3.mkv", CreatedAt: at(2)},
	}
	for _, e := range episodes {
		require.NoError(t, repos.Media.Create(&e))
	}

	svc := NewMediaService(repos.Media, repos.Series, repos.WatchHistory, repos.Favorite, repos.WatchLater, repos.Library, repos.PlaybackStats, nil, zap.NewNop().Sugar())
	return svc, repos.Media, repos.Series
}

func TestListMixedFilteredMatchesLegacyPagination(t *testing.T) {
	svc, mediaRepo, seriesRepo := newMixedPageTestEnv(t)

	cases := []struct {
		name   string
		page   int
		size   int
		filter MixedListFilter
	}{
		{"默认按时间倒序", 1, 3, MixedListFilter{}},
		{"默认第二页", 2, 3, MixedListFilter{}},
		{"按标题升序", 1, 4, MixedListFilter{Sort: "title", Order: "asc"}},
		{"按年份降序", 1, 4, MixedListFilter{Sort: "year", Order: "desc"}},
		{"按评分升序", 1, 4, MixedListFilter{Sort: "rating", Order: "asc"}},
		{"仅电影", 1, 2, MixedListFilter{ContentType: "movie", Sort: "title", Order: "asc"}},
		{"仅剧集", 1, 2, MixedListFilter{ContentType: "series"}},
		{"关键词命中title", 1, 10, MixedListFilter{Query: "gamma"}},
		{"关键词命中剧名", 1, 10, MixedListFilter{Query: "story"}},
		{"年份区间", 1, 10, MixedListFilter{YearFrom: 2020, YearTo: 2022}},
		{"展平分集默认", 1, 4, MixedListFilter{IncludeEpisodes: true}},
		{"展平分集按年份", 1, 20, MixedListFilter{IncludeEpisodes: true, Sort: "year", Order: "desc"}},
		{"越界页", 9, 3, MixedListFilter{}},
		{"大size兜底", 1, 5000, MixedListFilter{}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var excludes []string // 测试无隐藏库
			want, err := legacyListMixedFiltered(mediaRepo, seriesRepo, excludes, tc.page, tc.size, tc.filter)
			require.NoError(t, err)
			got, err := svc.ListMixedFiltered(tc.page, tc.size, tc.filter)
			require.NoError(t, err)

			require.Equal(t, want.Total, got.Total, "total 不一致")
			require.Equal(t, want.MovieCount, got.MovieCount, "movie_count 不一致")
			require.Equal(t, want.SeriesCount, got.SeriesCount, "series_count 不一致")
			require.Len(t, got.Items, len(want.Items), "当前页条数不一致")

			wantKeys := make([]string, len(want.Items))
			for i, it := range want.Items {
				wantKeys[i] = mixedItemKey(it)
			}
			gotKeys := make([]string, len(got.Items))
			for i, it := range got.Items {
				gotKeys[i] = mixedItemKey(it)
			}
			require.Equal(t, wantKeys, gotKeys, "当前页类型+ID 顺序不一致")
		})
	}
}

// TestListMixedFilteredEpisodeMetadata 验证展平分集时回填的所属剧集元数据，
// 供前端海报/剧名回退使用（旧路径依赖 Preload("Series")）。
func TestListMixedFilteredEpisodeMetadata(t *testing.T) {
	svc, _, _ := newMixedPageTestEnv(t)
	result, err := svc.ListMixedFiltered(1, 20, MixedListFilter{IncludeEpisodes: true, ContentType: "all"})
	require.NoError(t, err)

	foundEpisodeWithSeries := false
	for _, item := range result.Items {
		if item.Type == "episode" && item.Media != nil && item.Media.Series != nil {
			foundEpisodeWithSeries = true
			require.NotEmpty(t, item.Media.Series.Title)
		}
	}
	require.True(t, foundEpisodeWithSeries, "展平分集应回填所属剧集元数据")
}

// TestListMixedFilteredDedupKeepsMergedStats 验证同名剧集去重后仍保留合并统计。
func TestListMixedFilteredDedupKeepsMergedStats(t *testing.T) {
	svc, _, _ := newMixedPageTestEnv(t)
	result, err := svc.ListMixedFiltered(1, 20, MixedListFilter{ContentType: "series"})
	require.NoError(t, err)

	// s-3 / s-4 标准化标题相同，应只保留一条，且 EpisodeCount 合并为 18。
	count := 0
	for _, item := range result.Items {
		if item.Series != nil && strings.HasPrefix(item.Series.Title, "双子星") {
			count++
			require.Equal(t, 18, item.Series.EpisodeCount, "同名剧集集数应合并")
		}
	}
	require.Equal(t, 1, count, "同名剧集应去重为一条")
}

// TestListMixedFilteredPaginationStable 逐页遍历，验证跨页无重复、无遗漏，
// 且各页按序拼接等于一次性全量结果（服务端分页的核心正确性）。
func TestListMixedFilteredPaginationStable(t *testing.T) {
	svc, _, _ := newMixedPageTestEnv(t)

	filters := []MixedListFilter{
		{},
		{Sort: "title", Order: "asc"},
		{Sort: "year", Order: "desc"},
		{Sort: "rating", Order: "desc"},
		{IncludeEpisodes: true},
		{IncludeEpisodes: true, Sort: "title", Order: "asc"},
	}
	const size = 2

	for _, filter := range filters {
		// 一次性全量取，作为基准顺序。
		all, err := svc.ListMixedFiltered(1, 1000, filter)
		require.NoError(t, err)
		allKeys := make([]string, len(all.Items))
		for i, it := range all.Items {
			allKeys[i] = mixedItemKey(it)
		}

		// 逐页取并拼接。
		var pagedKeys []string
		seen := map[string]bool{}
		for page := 1; ; page++ {
			result, err := svc.ListMixedFiltered(page, size, filter)
			require.NoError(t, err)
			if len(result.Items) == 0 {
				break
			}
			require.Equal(t, all.Total, result.Total, "每页 total 应稳定")
			for _, it := range result.Items {
				k := mixedItemKey(it)
				require.False(t, seen[k], "跨页出现重复项: %s", k)
				seen[k] = true
				pagedKeys = append(pagedKeys, k)
			}
			if page > 1000 {
				t.Fatal("分页未收敛，疑似死循环")
			}
		}

		require.Equal(t, allKeys, pagedKeys, "逐页拼接顺序应与全量一致")
	}
}

// 确保 sort 包在 reference 之外仍被使用（避免误删 import 时的构建失败信号）。
var _ = sort.Strings

// BenchmarkMixedPageVsLegacy 对比服务端分页与旧全表加载的翻页性能。
// 数据规模：1 电影库 + 200 剧集 + 3000 电影 + 12000 分集，翻第 40 页（size 30）。
func BenchmarkMixedPageVsLegacy(b *testing.B) {
	dbName := "file:" + strings.ReplaceAll(b.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dbName), &gorm.Config{})
	require.NoError(b, err)
	require.NoError(b, db.AutoMigrate(&model.Library{}, &model.Media{}, &model.Series{}))
	repos := repository.NewRepositories(db)
	require.NoError(b, repos.Library.Create(&model.Library{ID: "lib-b", Name: "bench", Path: "/b", Type: "mixed"}))

	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	// 200 剧集
	for i := 0; i < 200; i++ {
		s := model.Series{ID: "s-" + strconv.Itoa(i), LibraryID: "lib-b", Title: "Series " + strconv.Itoa(i), FolderPath: "/b/s" + strconv.Itoa(i), EpisodeCount: 1, CreatedAt: base}
		require.NoError(b, repos.Series.Create(&s))
	}
	// 3000 电影 + 12000 分集，批量插入
	medias := make([]model.Media, 0, 15000)
	for i := 0; i < 3000; i++ {
		medias = append(medias, model.Media{ID: "m-" + strconv.Itoa(i), LibraryID: "lib-b", Title: "Movie " + strconv.Itoa(i), MediaType: "movie", FilePath: "/b/m" + strconv.Itoa(i), CreatedAt: base.AddDate(0, 0, i%365)})
	}
	for i := 0; i < 12000; i++ {
		medias = append(medias, model.Media{ID: "e-" + strconv.Itoa(i), LibraryID: "lib-b", Title: "E" + strconv.Itoa(i), MediaType: "episode", SeriesID: "s-" + strconv.Itoa(i%200), FilePath: "/b/e" + strconv.Itoa(i), CreatedAt: base.AddDate(0, 0, i%365)})
	}
	require.NoError(b, db.CreateInBatches(medias, 100).Error)

	svc := NewMediaService(repos.Media, repos.Series, repos.WatchHistory, repos.Favorite, repos.WatchLater, repos.Library, repos.PlaybackStats, nil, zap.NewNop().Sugar())
	filter := MixedListFilter{IncludeEpisodes: true}
	const page, size = 40, 30

	b.Run("legacy-in-memory", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_, err := legacyListMixedFiltered(repos.Media, repos.Series, nil, page, size, filter)
			require.NoError(b, err)
		}
	})
	b.Run("server-side-paging", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_, err := svc.ListMixedFiltered(page, size, filter)
			require.NoError(b, err)
		}
	})
}
