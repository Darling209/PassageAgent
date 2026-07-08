-- 文章生成检查点表
-- 用于支持中断恢复（Resume）功能
-- 每完成一个原子步骤即持久化检查点，恢复时跳过已完成步骤

CREATE TABLE IF NOT EXISTS article_checkpoint (
    id             BIGINT AUTO_INCREMENT PRIMARY KEY          COMMENT '主键',
    taskId         VARCHAR(64)  NOT NULL                       COMMENT '任务ID',
    checkpointKey  VARCHAR(128) NOT NULL                       COMMENT '检查点标识（如 PHASE3_CHAPTER_2_CONTENT）',
    checkpointData JSON         NULL                           COMMENT '该步骤的完整中间结果',
    status         VARCHAR(20)  DEFAULT 'PENDING'              COMMENT '状态：PENDING/RUNNING/DONE/FAILED',
    retryCount     INT          DEFAULT 0                      COMMENT '重试次数',
    errorMessage   TEXT         NULL                           COMMENT '错误信息',
    createTime     DATETIME     DEFAULT CURRENT_TIMESTAMP      COMMENT '创建时间',
    updateTime     DATETIME     DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '更新时间',
    UNIQUE KEY uk_task_checkpoint (taskId, checkpointKey),
    INDEX idx_taskId (taskId),
    INDEX idx_status (status)
) COMMENT '文章生成检查点表' COLLATE utf8mb4_unicode_ci;
