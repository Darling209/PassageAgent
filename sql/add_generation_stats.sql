-- 新增 generation_stats 列，记录文章生成的统计信息（耗时/Token/工具调用）
ALTER TABLE article
    ADD COLUMN generationStats JSON DEFAULT NULL COMMENT '生成统计(耗时/token/工具调用)'
    AFTER completedTime;
