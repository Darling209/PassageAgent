-- 新增签到记录表（每日签到 +1 创作配额）
CREATE TABLE IF NOT EXISTS check_in_record (
    id          BIGINT PRIMARY KEY AUTO_INCREMENT COMMENT '主键',
    userId      BIGINT NOT NULL COMMENT '用户ID',
    checkInDate DATE   NOT NULL COMMENT '签到日期（服务器本地日期）',
    createTime  DATETIME DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
    updateTime  DATETIME DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '更新时间',
    UNIQUE KEY uk_user_date (userId, checkInDate),
    INDEX idx_checkInDate (checkInDate)
) COMMENT '签到记录表' COLLATE = utf8mb4_unicode_ci;
