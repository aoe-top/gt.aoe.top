CREATE TABLE IF NOT EXISTS site_migrations (
    name text PRIMARY KEY,
    applied_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS works (
    slug text PRIMARY KEY,
    content jsonb NOT NULL,
    published boolean NOT NULL DEFAULT false,
    updated_at timestamptz NOT NULL DEFAULT now(),
    views bigint NOT NULL DEFAULT 0,
    likes bigint NOT NULL DEFAULT 0,
    downloads bigint NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS releases (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    work_slug text NOT NULL REFERENCES works(slug) ON DELETE CASCADE,
    version text NOT NULL,
    published_at timestamptz NOT NULL,
    size_bytes bigint NOT NULL CHECK (size_bytes >= 0),
    notes text NOT NULL,
    url text NOT NULL,
    UNIQUE(work_slug, version)
);
ALTER TABLE releases ADD COLUMN IF NOT EXISTS github_id bigint;
CREATE UNIQUE INDEX IF NOT EXISTS releases_by_github_id ON releases(github_id) WHERE github_id IS NOT NULL;
CREATE TABLE IF NOT EXISTS github_deliveries (
    id text PRIMARY KEY,
    received_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS github_deliveries_by_time ON github_deliveries(received_at);
CREATE INDEX IF NOT EXISTS releases_by_work ON releases(work_slug, published_at DESC, id DESC);
CREATE TABLE IF NOT EXISTS assets (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    filename text NOT NULL,
    mime text NOT NULL,
    data bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS work_likes (
    work_slug text NOT NULL REFERENCES works(slug) ON DELETE CASCADE,
    visitor text NOT NULL,
    PRIMARY KEY (work_slug, visitor)
);

CREATE TABLE IF NOT EXISTS site_profile (
    id boolean PRIMARY KEY CHECK (id),
    content jsonb NOT NULL
);
INSERT INTO site_profile(id, content) VALUES (true, '{
    "heroDescription":"为单机游戏打造的现代内置修改器。无需切出游戏窗口，按下快捷键即可在游戏中呼出控制面板，支持键鼠与手柄操作。",
    "heroImage":"/images/hero.jpg",
    "authorName":"小莫",
    "authorBio":"热爱单机游戏与开源工具开发，希望通过 GlossTrainer 为玩家提供干净、纯粹、无需切屏的游戏内置辅助体验。",
    "authorAvatar":"/images/author.webp"
}') ON CONFLICT DO NOTHING;

WITH migration AS (
    INSERT INTO site_migrations(name) VALUES ('default-author-avatar-webp')
    ON CONFLICT DO NOTHING
    RETURNING name
)
UPDATE site_profile
SET content = jsonb_set(content, '{authorAvatar}', '"/images/author.webp"')
WHERE id AND content->>'authorAvatar' = '/images/author.jpg'
  AND EXISTS (SELECT 1 FROM migration);
