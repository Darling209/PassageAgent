-- 站内通知表（RabbitMQ 事件总线 → 通知落库，WebSocket 实时推送）
-- eventId 唯一键：事件幂等键，webhook 重复回调/消费者重投不产生重复通知
CREATE TABLE `notification` (
  `id` BIGINT AUTO_INCREMENT PRIMARY KEY,
  `userId` BIGINT NOT NULL,
  `eventId` VARCHAR(64) NOT NULL COMMENT '事件幂等键',
  `type` VARCHAR(32) NOT NULL COMMENT 'task.completed/task.failed/payment.succeeded/checkin.created',
  `title` VARCHAR(128) NOT NULL,
  `content` VARCHAR(512) NOT NULL,
  `isRead` TINYINT NOT NULL DEFAULT 0,
  `taskId` VARCHAR(64) DEFAULT NULL COMMENT '关联任务，前端点击跳转 /article/:taskId',
  `createTime` DATETIME DEFAULT CURRENT_TIMESTAMP,
  `updateTime` DATETIME DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  `isDelete` TINYINT NOT NULL DEFAULT 0,
  UNIQUE KEY `uk_event` (`eventId`),
  KEY `idx_user_read_time` (`userId`, `isRead`, `createTime`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
