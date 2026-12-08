package repository

import (
	"github.com/fan-video/fan-video/internal/model"
	"gorm.io/gorm"
)

// ==================== V3: VideoChapterRepo ====================

type VideoChapterRepo struct {
	db *gorm.DB
}

func (r *VideoChapterRepo) Create(chapter *model.VideoChapter) error {
	return r.db.Create(chapter).Error
}
func (r *VideoChapterRepo) ListByMediaID(mediaID string) ([]model.VideoChapter, error) {
	var chapters []model.VideoChapter
	err := r.db.Where("media_id = ?", mediaID).Order("start_time ASC").Find(&chapters).Error
	return chapters, err
}
func (r *VideoChapterRepo) DeleteByMediaID(mediaID string) error {
	return r.db.Where("media_id = ?", mediaID).Delete(&model.VideoChapter{}).Error
}
func (r *VideoChapterRepo) FindByID(id string) (*model.VideoChapter, error) {
	var chapter model.VideoChapter
	err := r.db.First(&chapter, "id = ?", id).Error
	return &chapter, err
}
func (r *VideoChapterRepo) Update(chapter *model.VideoChapter) error { return r.db.Save(chapter).Error }
func (r *VideoChapterRepo) Delete(id string) error {
	return r.db.Delete(&model.VideoChapter{}, "id = ?", id).Error
}

// ReplaceByMediaID 原子替换一个媒体的全部章节，避免重算期间出现“先删后写失败”的空窗。
func (r *VideoChapterRepo) ReplaceByMediaID(mediaID string, chapters []model.VideoChapter) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("media_id = ?", mediaID).Delete(&model.VideoChapter{}).Error; err != nil {
			return err
		}
		if len(chapters) == 0 {
			return nil
		}
		return tx.Create(&chapters).Error
	})
}

// ==================== V3: VideoHighlightRepo ====================

type VideoHighlightRepo struct{ db *gorm.DB }

func (r *VideoHighlightRepo) Create(highlight *model.VideoHighlight) error {
	return r.db.Create(highlight).Error
}
func (r *VideoHighlightRepo) ListByMediaID(mediaID string) ([]model.VideoHighlight, error) {
	var highlights []model.VideoHighlight
	err := r.db.Where("media_id = ?", mediaID).Order("score DESC, start_time ASC").Find(&highlights).Error
	return highlights, err
}
func (r *VideoHighlightRepo) FindByID(id string) (*model.VideoHighlight, error) {
	var highlight model.VideoHighlight
	err := r.db.First(&highlight, "id = ?", id).Error
	return &highlight, err
}
func (r *VideoHighlightRepo) Update(highlight *model.VideoHighlight) error {
	return r.db.Save(highlight).Error
}
func (r *VideoHighlightRepo) DeleteByMediaID(mediaID string) error {
	return r.db.Where("media_id = ?", mediaID).Delete(&model.VideoHighlight{}).Error
}
func (r *VideoHighlightRepo) Delete(id string) error {
	return r.db.Delete(&model.VideoHighlight{}, "id = ?", id).Error
}

// ListAllMediaIDs 返回存在精彩片段记录的全部媒体 ID（去重）。
func (r *VideoHighlightRepo) ListAllMediaIDs() ([]string, error) {
	var ids []string
	err := r.db.Model(&model.VideoHighlight{}).Distinct().Pluck("media_id", &ids).Error
	return ids, err
}

// CountAll 统计全库精彩片段总数。
func (r *VideoHighlightRepo) CountAll() (int64, error) {
	var n int64
	err := r.db.Model(&model.VideoHighlight{}).Count(&n).Error
	return n, err
}

// ReplaceByMediaID 原子替换一个媒体的全部精彩片段。
func (r *VideoHighlightRepo) ReplaceByMediaID(mediaID string, highlights []model.VideoHighlight) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("media_id = ?", mediaID).Delete(&model.VideoHighlight{}).Error; err != nil {
			return err
		}
		if len(highlights) == 0 {
			return nil
		}
		return tx.Create(&highlights).Error
	})
}

// ReplaceNonManualByMediaID 原子替换一个媒体的全部自动生成片段（ffmpeg / ai 等），
// 保留 Source=manual 的手动导入片段，避免自动重分析误删用户手工片段。
func (r *VideoHighlightRepo) ReplaceNonManualByMediaID(mediaID string, highlights []model.VideoHighlight) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("media_id = ? AND source != ?", mediaID, "manual").Delete(&model.VideoHighlight{}).Error; err != nil {
			return err
		}
		if len(highlights) == 0 {
			return nil
		}
		return tx.Create(&highlights).Error
	})
}

// ReplaceManualByMediaID 原子替换一个媒体的全部手动导入片段（Source=manual），
// 保留自动生成（ffmpeg/ai）片段，用于手动片段重复导入时保持幂等。
func (r *VideoHighlightRepo) ReplaceManualByMediaID(mediaID string, highlights []model.VideoHighlight) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("media_id = ? AND source = ?", mediaID, "manual").Delete(&model.VideoHighlight{}).Error; err != nil {
			return err
		}
		if len(highlights) == 0 {
			return nil
		}
		return tx.Create(&highlights).Error
	})
}

// DeleteManualByMediaID 删除一个媒体的全部手动导入片段（Source=manual），
// 自动生成（ffmpeg/ai）片段不受影响。用于「本地生成精彩片段」的删除/重置。
func (r *VideoHighlightRepo) DeleteManualByMediaID(mediaID string) error {
	return r.db.Where("media_id = ? AND source = ?", mediaID, "manual").Delete(&model.VideoHighlight{}).Error
}

// DeleteAutoByMediaID 删除一个媒体的全部自动分析片段（Source != manual），
// 手动片段不受影响。用于「删除全库分析产物」。
func (r *VideoHighlightRepo) DeleteAutoByMediaID(mediaID string) error {
	return r.db.Where("media_id = ? AND source <> ?", mediaID, "manual").Delete(&model.VideoHighlight{}).Error
}

// DeleteAllAuto 删除全库所有自动分析片段（Source != manual），保留手动片段。
func (r *VideoHighlightRepo) DeleteAllAuto() (int64, error) {
	result := r.db.Where("source <> ? OR source IS NULL", "manual").Delete(&model.VideoHighlight{})
	return result.RowsAffected, result.Error
}

// CountAllNonManual 统计非手动片段数（删除分析产物的报告用）。
func (r *VideoHighlightRepo) CountAllNonManual() (int64, error) {
	var n int64
	err := r.db.Model(&model.VideoHighlight{}).Where("source <> ? OR source IS NULL", "manual").Count(&n).Error
	return n, err
}

// ListAutoMediaIDs 返回所有含自动分析片段的 mediaID（去重），用于删除分析产物时定位缓存目录。
func (r *VideoHighlightRepo) ListAutoMediaIDs() ([]string, error) {
	var ids []string
	err := r.db.Model(&model.VideoHighlight{}).
		Where("source <> ? OR source IS NULL", "manual").
		Distinct().Pluck("media_id", &ids).Error
	return ids, err
}

// CountByType 统计指定类型的分析任务数。
func (r *AIAnalysisTaskRepo) CountByType(taskType string) (int64, error) {
	var n int64
	err := r.db.Model(&model.AIAnalysisTask{}).Where("task_type = ?", taskType).Count(&n).Error
	return n, err
}

// ==================== V3: AIAnalysisTaskRepo ====================

type AIAnalysisTaskRepo struct{ db *gorm.DB }

func (r *AIAnalysisTaskRepo) Create(task *model.AIAnalysisTask) error { return r.db.Create(task).Error }
func (r *AIAnalysisTaskRepo) FindByID(id string) (*model.AIAnalysisTask, error) {
	var task model.AIAnalysisTask
	err := r.db.First(&task, "id = ?", id).Error
	return &task, err
}
func (r *AIAnalysisTaskRepo) Update(task *model.AIAnalysisTask) error { return r.db.Save(task).Error }
func (r *AIAnalysisTaskRepo) ListByMediaID(mediaID string) ([]model.AIAnalysisTask, error) {
	var tasks []model.AIAnalysisTask
	err := r.db.Where("media_id = ?", mediaID).Order("created_at DESC").Find(&tasks).Error
	return tasks, err
}
func (r *AIAnalysisTaskRepo) DeleteByMediaID(mediaID string) error {
	return r.db.Where("media_id = ?", mediaID).Delete(&model.AIAnalysisTask{}).Error
}
func (r *AIAnalysisTaskRepo) ListByStatus(status string, limit int) ([]model.AIAnalysisTask, error) {
	var tasks []model.AIAnalysisTask
	err := r.db.Where("status = ?", status).Order("created_at ASC").Limit(limit).Find(&tasks).Error
	return tasks, err
}
func (r *AIAnalysisTaskRepo) FindActiveByMediaAndType(mediaID, taskType string) (*model.AIAnalysisTask, error) {
	var task model.AIAnalysisTask
	err := r.db.Where("media_id = ? AND task_type = ? AND status IN ?", mediaID, taskType, []string{"pending", "running"}).Order("created_at DESC").First(&task).Error
	return &task, err
}
func (r *AIAnalysisTaskRepo) MarkRunningInterrupted(taskType string) error {
	return r.db.Model(&model.AIAnalysisTask{}).
		Where("task_type = ? AND status IN ?", taskType, []string{"pending", "running"}).
		Updates(map[string]any{
			"status": "interrupted", "stage": "interrupted", "error": "服务重启导致任务中断，请重新分析",
		}).Error
}

// ==================== V3: CoverCandidateRepo ====================

type CoverCandidateRepo struct{ db *gorm.DB }

func (r *CoverCandidateRepo) Create(candidate *model.CoverCandidate) error {
	return r.db.Create(candidate).Error
}
func (r *CoverCandidateRepo) ListByMediaID(mediaID string) ([]model.CoverCandidate, error) {
	var candidates []model.CoverCandidate
	err := r.db.Where("media_id = ?", mediaID).Order("score DESC").Find(&candidates).Error
	return candidates, err
}
func (r *CoverCandidateRepo) DeleteByMediaID(mediaID string) error {
	return r.db.Where("media_id = ?", mediaID).Delete(&model.CoverCandidate{}).Error
}
func (r *CoverCandidateRepo) SelectCover(mediaID, candidateID string) error {
	r.db.Model(&model.CoverCandidate{}).Where("media_id = ?", mediaID).Update("is_selected", false)
	return r.db.Model(&model.CoverCandidate{}).Where("id = ?", candidateID).Update("is_selected", true).Error
}
