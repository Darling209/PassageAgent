package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// MemoryCache 记忆缓存层（Redis）
type MemoryCache struct {
	client *redis.Client
}

// NewMemoryCache 创建记忆缓存
func NewMemoryCache(client *redis.Client) *MemoryCache {
	return &MemoryCache{client: client}
}

// 缓存 Key 前缀
const (
	cacheKeySemantic = "memory:semantic:%d"
	cacheKeyWorking  = "memory:working:%s"
	cacheKeyTurns    = "memory:turns:%s"
	cacheTTLSemantic = 1 * time.Hour
	cacheTTLWorking  = 24 * time.Hour
)

// GetSemanticProfile 获取缓存的用户画像文本
func (c *MemoryCache) GetSemanticProfile(ctx context.Context, userID int64) (string, error) {
	key := fmt.Sprintf(cacheKeySemantic, userID)
	val, err := c.client.Get(ctx, key).Result()
	if err != nil {
		return "", err
	}
	return val, nil
}

// CacheSemanticProfile 缓存用户画像文本
func (c *MemoryCache) CacheSemanticProfile(ctx context.Context, userID int64, text string) error {
	key := fmt.Sprintf(cacheKeySemantic, userID)
	return c.client.Set(ctx, key, text, cacheTTLSemantic).Err()
}

// InvalidateSemanticProfile 失效用户画像缓存
func (c *MemoryCache) InvalidateSemanticProfile(ctx context.Context, userID int64) error {
	key := fmt.Sprintf(cacheKeySemantic, userID)
	return c.client.Del(ctx, key).Err()
}

// CacheWorkingMemory 缓存工作记忆对话
func (c *MemoryCache) CacheWorkingMemory(ctx context.Context, taskID string, turnsJSON string) error {
	key := fmt.Sprintf(cacheKeyWorking, taskID)
	return c.client.Set(ctx, key, turnsJSON, cacheTTLWorking).Err()
}

// GetWorkingMemory 获取缓存的工作记忆
func (c *MemoryCache) GetWorkingMemory(ctx context.Context, taskID string) (string, error) {
	key := fmt.Sprintf(cacheKeyWorking, taskID)
	return c.client.Get(ctx, key).Result()
}

// PushWriteTask 将异步写入任务推入队列
func (c *MemoryCache) PushWriteTask(ctx context.Context, taskJSON string) error {
	return c.client.LPush(ctx, "memory:write_queue", taskJSON).Err()
}

// PopWriteTask 从队列中取出写入任务
func (c *MemoryCache) PopWriteTask(ctx context.Context) (string, error) {
	return c.client.RPop(ctx, "memory:write_queue").Result()
}

// WriteTask 异步写入任务载体
type WriteTask struct {
	Type    string          `json:"type"`    // "episode" | "semantic" | "conversation"
	Payload json.RawMessage `json:"payload"`
}
