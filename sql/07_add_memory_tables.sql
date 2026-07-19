-- ==========================================
-- 记忆模块 — 3 张核心表
-- ==========================================

-- 1. 情景记忆表：记录用户写作各阶段的决策和反馈
CREATE TABLE IF NOT EXISTS `agent_memory_episode` (
    `id`            BIGINT PRIMARY KEY AUTO_INCREMENT,
    `episode_id`    VARCHAR(64) NOT NULL,
    `task_id`       VARCHAR(64) NOT NULL,
    `user_id`       BIGINT NOT NULL,
    `episode_type`  VARCHAR(32) NOT NULL,
    `summary`       TEXT,
    `key_decisions` JSON,
    `user_feedback` JSON,
    `importance`    DECIMAL(3,2) DEFAULT 0.5,
    `access_count`  INT DEFAULT 0,
    `create_time`   TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    `update_time`   TIMESTAMP DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    `is_delete`     TINYINT DEFAULT 0,
    UNIQUE INDEX `uk_episode` (`episode_id`),
    INDEX `idx_user_type` (`user_id`, `episode_type`),
    INDEX `idx_create_time` (`create_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 2. 语义记忆表：用户写作画像（风格偏好、结构偏好等长期记忆）
CREATE TABLE IF NOT EXISTS `agent_memory_semantic` (
    `id`             BIGINT PRIMARY KEY AUTO_INCREMENT,
    `profile_id`     VARCHAR(64) NOT NULL,
    `user_id`        BIGINT NOT NULL,
    `memory_type`    VARCHAR(32) NOT NULL,
    `memory_key`     VARCHAR(128) NOT NULL,
    `memory_value`   TEXT NOT NULL,
    `confidence`     DECIMAL(3,2) DEFAULT 0.5,
    `evidence_count` INT DEFAULT 1,
    `create_time`    TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    `update_time`    TIMESTAMP DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    `is_delete`      TINYINT DEFAULT 0,
    UNIQUE INDEX `uk_user_key` (`user_id`, `memory_type`, `memory_key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 3. 对话记忆表：用户与 AI 的对话轮次记录
CREATE TABLE IF NOT EXISTS `agent_memory_conversation` (
    `id`          BIGINT PRIMARY KEY AUTO_INCREMENT,
    `task_id`     VARCHAR(64) NOT NULL,
    `user_id`     BIGINT NOT NULL,
    `turn_index`  INT NOT NULL,
    `role`        VARCHAR(16) NOT NULL,
    `content`     TEXT NOT NULL,
    `create_time` TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    INDEX `idx_task_turn` (`task_id`, `turn_index`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
