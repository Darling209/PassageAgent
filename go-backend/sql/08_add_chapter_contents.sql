-- 新增章节独立内容字段
ALTER TABLE article ADD COLUMN chapterContents TEXT NULL COMMENT '各章节独立内容（JSON map: section序号→Markdown）';
