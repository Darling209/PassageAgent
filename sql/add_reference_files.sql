-- 多模态数据输入功能：参考文件表
CREATE TABLE IF NOT EXISTS `reference_file` (
    `id`          BIGINT       NOT NULL AUTO_INCREMENT COMMENT '主键',
    `fileId`      VARCHAR(64)  NOT NULL COMMENT '文件唯一标识 (UUID)',
    `taskId`      VARCHAR(64)  NOT NULL COMMENT '关联的任务ID（创建时即绑定）',
    `userId`      BIGINT       NOT NULL COMMENT '上传用户ID',
    `fileName`    VARCHAR(512) NOT NULL COMMENT '原始文件名',
    `fileType`    VARCHAR(32)  NOT NULL COMMENT '文件类型: IMAGE/DOCUMENT/TABLE',
    `mimeType`    VARCHAR(128) NOT NULL COMMENT 'MIME 类型',
    `fileSize`    BIGINT       NOT NULL COMMENT '文件大小 (bytes)',
    `cosUrl`      VARCHAR(1024) NOT NULL COMMENT 'COS 存储 URL',
    `parsedText`  LONGTEXT     DEFAULT NULL COMMENT '解析后的文本内容（文档/表格）',
    `status`      VARCHAR(32)  NOT NULL DEFAULT 'IN_USE' COMMENT '状态: IN_USE/PROCESSED/EXPIRED',
    `expireTime`  DATETIME     DEFAULT NULL COMMENT '过期时间',
    `createTime`  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    `updateTime`  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (`id`),
    UNIQUE INDEX `uk_fileId` (`fileId`),
    INDEX `idx_taskId` (`taskId`),
    INDEX `idx_userId` (`userId`),
    INDEX `idx_status` (`status`),
    INDEX `idx_expireTime` (`expireTime`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='参考文件表';
