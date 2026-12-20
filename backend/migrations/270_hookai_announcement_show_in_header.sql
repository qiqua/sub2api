-- 支持按公告独立配置是否在控制台顶栏自动轮播展示
ALTER TABLE announcements ADD COLUMN IF NOT EXISTS show_in_header BOOLEAN NOT NULL DEFAULT FALSE;
