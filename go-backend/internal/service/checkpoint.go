package service

import (
	"encoding/json"
	"fmt"
	"log"

	aimodel "github.com/yupi/ai-passage-creator/internal/model"
	"github.com/yupi/ai-passage-creator/internal/store"
)

// CheckpointService 检查点服务
// 管理文章生成的检查点持久化与恢复
type CheckpointService struct {
	store        *store.CheckpointStore
	articleStore *store.ArticleStore
}

// NewCheckpointService 创建检查点服务
func NewCheckpointService(cpStore *store.CheckpointStore, articleStore *store.ArticleStore) *CheckpointService {
	return &CheckpointService{
		store:        cpStore,
		articleStore: articleStore,
	}
}

// SaveCheckpoint 保存检查点（幂等）
// 使用 INSERT ON DUPLICATE KEY UPDATE 语义，重复写入也不会报错
func (s *CheckpointService) SaveCheckpoint(taskID, key string, data interface{}, status string) error {
	var dataJSON *string
	if data != nil {
		bytes, err := json.Marshal(data)
		if err != nil {
			return fmt.Errorf("序列化检查点数据失败: %w", err)
		}
		dataStr := string(bytes)
		dataJSON = &dataStr
	}

	cp := &aimodel.ArticleCheckpoint{
		TaskID:         taskID,
		CheckpointKey:  key,
		CheckpointData: dataJSON,
		Status:         status,
	}

	if err := s.store.Save(cp); err != nil {
		log.Printf("保存检查点失败, taskId=%s, key=%s, error=%v", taskID, key, err)
		return err
	}

	log.Printf("检查点已保存, taskId=%s, key=%s, status=%s", taskID, key, status)
	return nil
}

// IsCheckpointDone 判断某检查点是否已完成
func (s *CheckpointService) IsCheckpointDone(taskID, key string) bool {
	cp, err := s.store.GetByKey(taskID, key)
	if err != nil {
		return false
	}
	return cp.Status == aimodel.CheckpointStatusDone
}

// LoadCheckpoint 读取检查点数据到目标对象
func (s *CheckpointService) LoadCheckpoint(taskID, key string, target interface{}) error {
	cp, err := s.store.GetByKey(taskID, key)
	if err != nil {
		return fmt.Errorf("读取检查点 %s 失败: %w", key, err)
	}

	if cp.CheckpointData == nil {
		return fmt.Errorf("检查点 %s 数据为空", key)
	}

	if err := json.Unmarshal([]byte(*cp.CheckpointData), target); err != nil {
		return fmt.Errorf("解析检查点 %s 数据失败: %w", key, err)
	}

	return nil
}

// BuildResumeState 从数据库和检查点重建 ArticleState
// 返回: (重建的状态, 应从哪个阶段继续, error)
// 应继续阶段: "phase1" / "phase2" / "phase3"
func (s *CheckpointService) BuildResumeState(taskID string) (*aimodel.ArticleState, string, error) {
	// 1. 从 article 表获取基础信息
	article, err := s.articleStore.GetByTaskID(taskID)
	if err != nil {
		return nil, "", fmt.Errorf("获取文章记录失败: %w", err)
	}

	state := &aimodel.ArticleState{
		TaskID: taskID,
		Style:  article.Style,
		Phase:  article.Phase,
	}

	if article.UserDescription != nil {
		state.UserDescription = *article.UserDescription
	}

	// 恢复标题
	if article.MainTitle != nil && article.SubTitle != nil {
		state.Title = &aimodel.TitleResult{
			MainTitle: *article.MainTitle,
			SubTitle:  *article.SubTitle,
		}
	}

	// 恢复配图方式
	if article.EnabledImageMethods != nil && *article.EnabledImageMethods != "" {
		var methods []string
		if err := json.Unmarshal([]byte(*article.EnabledImageMethods), &methods); err == nil {
			state.EnabledImageMethods = methods
		}
	}

	// 恢复大纲
	if article.Outline != nil {
		var sections []aimodel.OutlineSection
		if err := json.Unmarshal([]byte(*article.Outline), &sections); err == nil {
			state.Outline = &aimodel.OutlineResult{Sections: sections}
		}
	}

	// 2. 根据阶段判断从哪继续
	switch article.Phase {
	case aimodel.PhaseTitleGenerating:
		// 标题还在生成中就失败，从头重试
		return state, "phase1", nil

	case aimodel.PhaseTitleSelecting:
		// 标题已生成，但用户未选择 — 无法自动恢复，需要用户操作
		return state, "user_confirm_title", nil

	case aimodel.PhaseOutlineGenerating:
		// 标题已选、大纲生成中
		if s.IsCheckpointDone(taskID, aimodel.CheckpointTitleOptions) {
			// 标题OK，大纲从头来
			return state, "phase2", nil
		}
		return state, "phase2", nil

	case aimodel.PhaseOutlineEditing:
		// 大纲已生成，等待用户确认
		return state, "user_confirm_outline", nil

	case aimodel.PhaseContentGenerating:
		// 正文生成中，从 phase3 继续（编排器内部检查章节级检查点）
		return state, "phase3", nil

	default:
		return state, "phase1", nil
	}
}

// CleanupCheckpoints 清理某任务的所有检查点（生成完成后调用）
func (s *CheckpointService) CleanupCheckpoints(taskID string) {
	if err := s.store.DeleteByTaskID(taskID); err != nil {
		log.Printf("清理检查点失败, taskId=%s, error=%v", taskID, err)
	} else {
		log.Printf("检查点已清理, taskId=%s", taskID)
	}
}

// DeleteCheckpoint 删除单个检查点
func (s *CheckpointService) DeleteCheckpoint(taskID, key string) {
	if err := s.store.Delete(taskID, key); err != nil {
		log.Printf("删除检查点失败, taskId=%s, key=%s, error=%v", taskID, key, err)
	}
}

// HasAnyCheckpoint 检查任务是否有检查点记录
func (s *CheckpointService) HasAnyCheckpoint(taskID string) bool {
	cps, err := s.store.ListByTaskID(taskID)
	if err != nil || len(cps) == 0 {
		return false
	}
	for _, cp := range cps {
		if cp.Status == aimodel.CheckpointStatusDone {
			return true
		}
	}
	return false
}

