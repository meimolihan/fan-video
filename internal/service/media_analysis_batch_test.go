package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fan-video/fan-video/internal/config"
	"github.com/fan-video/fan-video/internal/model"
	"github.com/fan-video/fan-video/internal/repository"
	"go.uber.org/zap"
)

func waitBatchIdle(t *testing.T, svc *MediaAnalysisService) BatchHighlightStatus {
	t.Helper()
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		snap := svc.SnapshotBatchHighlights()
		if !snap.Running {
			return snap
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatal("批量任务超时未结束")
	return BatchHighlightStatus{}
}

func TestBatchHighlightStopStatusConverges(t *testing.T) {
	svc := &MediaAnalysisService{}

	svc.batch.mu.Lock()
	svc.batch.running = true
	svc.batch.status = BatchHighlightStatusRunning
	svc.batch.stopRequested = true
	svc.batch.total = 10
	svc.batch.processed = 3
	svc.batch.aborted = 7
	svc.batch.mu.Unlock()

	running := svc.snapshotBatch()
	if running.Status != BatchHighlightStatusRunning || !running.StopRequested {
		t.Fatalf("停止中应仍为 running，实际 %+v", running)
	}
	if running.Remaining != 0 {
		t.Fatalf("已处理+已取消应覆盖全部任务，未处理应为 0，实际 %d", running.Remaining)
	}

	svc.finishBatch()
	final := svc.snapshotBatch()
	if final.Status != BatchHighlightStatusStopped {
		t.Fatalf("停止后状态应为 stopped，实际 %s", final.Status)
	}
	if !final.StopRequested {
		t.Fatal("stopped 状态应保留 stop_requested，直到下一次启动")
	}
	if final.Running || final.FinishedAt == nil {
		t.Fatalf("停止后应结束并写入完成时间: %+v", final)
	}
	if final.Processed+final.Aborted != final.Total {
		t.Fatalf("计数应自洽: %d+%d != %d", final.Processed, final.Aborted, final.Total)
	}

	// remaining 钳位：异常多计也不应出现负数。
	svc.batch.mu.Lock()
	svc.batch.processed = 11
	svc.batch.aborted = 0
	svc.batch.mu.Unlock()
	if got := svc.snapshotBatch().Remaining; got != 0 {
		t.Fatalf("remaining 应钳位为 0，实际 %d", got)
	}
}

func TestBatchHighlightsAndClearAll(t *testing.T) {
	requireFFmpeg(t)
	db := setupTestDB(t)
	repos := repository.NewRepositories(db)

	root := t.TempDir()
	cfg := &config.Config{}
	cfg.App.DataDir = filepath.Join(root, "data")
	cfg.Cache.CacheDir = filepath.Join(root, "cache")
	cfg.App.FFmpegPath = "ffmpeg"

	makeVideo := func(name string) *model.Media {
		p := filepath.Join(root, name+".mp4")
		createTestVideo(t, p, 3)
		m := &model.Media{ID: "batch-" + name, Title: name, FilePath: p, FileSize: 1}
		if err := db.Create(m).Error; err != nil {
			t.Fatal(err)
		}
		return m
	}
	a := makeVideo("a")
	b := makeVideo("b")
	c := makeVideo("c")
	_ = b

	// c 已有精彩片段 → 批处理应跳过
	if err := db.Create(&model.VideoHighlight{MediaID: c.ID, Title: "已有", StartTime: 0.5, EndTime: 1.5}).Error; err != nil {
		t.Fatal(err)
	}

	svc := NewMediaAnalysisService(cfg, repos.Media, repos.VideoHighlight, repos.AIAnalysisTask, zap.NewNop().Sugar())

	status, err := svc.StartBatchHighlights(BatchHighlightModeBalanced)
	if err != nil {
		t.Fatalf("启动批处理失败: %v", err)
	}
	if status.Total != 3 {
		t.Fatalf("总数应为 3，实际 %d", status.Total)
	}
	if status.Mode != BatchHighlightModeBalanced || status.Parallelism != 1 {
		t.Fatalf("均衡模式应为 balanced/1，实际 %s/%d", status.Mode, status.Parallelism)
	}

	final := waitBatchIdle(t, svc)
	if final.Processed != 2 || final.Skipped != 1 || final.Failed != 0 {
		t.Fatalf("结果应为 成功2/跳过1/失败0，实际 %+v", final)
	}
	if final.Remaining != 0 {
		t.Fatalf("未处理应为 0，实际 %d", final.Remaining)
	}
	if final.FinishedAt == nil {
		t.Fatal("结束后应有完成时间")
	}

	// a、b 的分析任务应成功完成（3 秒无声测试视频可能产出 0 条片段，
	// 但任务状态必须是 completed——批处理编排断言以此为准）
	for _, id := range []string{a.ID, b.ID} {
		tasks, err := repos.AIAnalysisTask.ListByMediaID(id)
		if err != nil {
			t.Fatalf("读取任务失败 %s: %v", id, err)
		}
		ok := false
		for _, task := range tasks {
			if task.Status == "completed" {
				ok = true
				break
			}
		}
		if !ok {
			t.Fatalf("%s 应有 completed 状态的分析任务: %+v", id, tasks)
		}
	}

	// 清空全部。注意：ListAllMediaIDs 只覆盖有片段记录的媒体（此处为 c），
	// 用 c 的产物目录验证文件清理。
	assetDir := filepath.Join(cfg.Cache.CacheDir, "media-analysis", c.ID, "previews")
	if err := os.MkdirAll(assetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mediaCount, highlightCount, err := svc.ClearAllHighlights()
	if err != nil {
		t.Fatalf("清空失败: %v", err)
	}
	if mediaCount < 1 || highlightCount < 1 {
		t.Fatalf("清空统计异常 media=%d highlights=%d", mediaCount, highlightCount)
	}
	n, _ := repos.VideoHighlight.CountAll()
	if n != 0 {
		t.Fatalf("清空后残留 %d 条", n)
	}
	if _, err := os.Stat(filepath.Join(cfg.Cache.CacheDir, "media-analysis", c.ID)); !os.IsNotExist(err) {
		t.Fatal("清空后媒体产物目录应被删除")
	}
}

// TestSelfHealGeneratedStatus 覆盖「本地生成检查不到」场景：
// 状态 generated、时长缓存缺失、磁盘无侧车的影片，应在启动本地生成前被复位为 pending。
func TestSelfHealGeneratedStatus(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "孤儿目录")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	videoPath := filepath.Join(dir, "孤片.mp4")
	if err := os.WriteFile(videoPath, []byte("dummy"), 0o644); err != nil {
		t.Fatal(err)
	}

	db := openMemoryDB(t)
	repos := repository.NewRepositories(db)
	cfg := &config.Config{}
	cfg.App.DataDir = filepath.Join(t.TempDir(), "data")
	cfg.Cache.CacheDir = filepath.Join(t.TempDir(), "cache")
	cfg.App.FFprobePath = filepath.Join(t.TempDir(), "no-such-ffprobe")

	if err := db.Create(&model.Media{
		ID: "mGenerated", Title: "孤儿", FilePath: videoPath,
		LocalHLStatus: model.LocalHLStatusGenerated,
	}).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewMediaAnalysisService(cfg, repos.Media, repos.VideoHighlight, repos.AIAnalysisTask, zap.NewNop().Sugar())
	svc.selfHealGeneratedStatus()

	var m model.Media
	if err := db.First(&m, "id = ?", "mGenerated").Error; err != nil {
		t.Fatal(err)
	}
	if m.LocalHLStatus != model.LocalHLStatusPending {
		t.Fatalf("期望自愈为 pending，实际 %s", m.LocalHLStatus)
	}
}

// TestClearAnalysisHighlightsKeepsManual 验证「删除全库分析产物」只删自动片段与缓存，
// 保留本地生成的 manual 片段。
func TestClearAnalysisHighlightsKeepsManual(t *testing.T) {
	db := openMemoryDB(t)
	repos := repository.NewRepositories(db)
	cfg := &config.Config{}
	cfg.App.DataDir = t.TempDir()
	cfg.Cache.CacheDir = t.TempDir()

	if err := db.Create(&model.Media{ID: "mA", Title: "A", FilePath: "/m/a.mp4"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.VideoHighlight{MediaID: "mA", Title: "手动", Source: "manual"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.VideoHighlight{MediaID: "mA", Title: "自动", Source: "ffmpeg"}).Error; err != nil {
		t.Fatal(err)
	}
	cacheDir := filepath.Join(cfg.Cache.CacheDir, "media-analysis", "mA")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}

	svc := NewMediaAnalysisService(cfg, repos.Media, repos.VideoHighlight, repos.AIAnalysisTask, zap.NewNop().Sugar())
	report, err := svc.ClearAnalysisHighlights()
	if err != nil {
		t.Fatalf("删除分析产物失败: %v", err)
	}
	if report.HighlightsDeleted != 1 || report.MediaAffected != 1 {
		t.Fatalf("期望删除 1 条自动片段，实际 %+v", report)
	}
	var manualCount, autoCount int64
	db.Model(&model.VideoHighlight{}).Where("source = ?", "manual").Count(&manualCount)
	db.Model(&model.VideoHighlight{}).Where("source <> ?", "manual").Count(&autoCount)
	if manualCount != 1 || autoCount != 0 {
		t.Fatalf("期望 manual=1 auto=0，实际 manual=%d auto=%d", manualCount, autoCount)
	}
	if _, err := os.Stat(cacheDir); !os.IsNotExist(err) {
		t.Fatal("分析缓存目录应被删除")
	}
}
