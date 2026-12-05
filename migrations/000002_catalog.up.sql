CREATE TABLE categories (
    id         NCHAR(36)     NOT NULL PRIMARY KEY,
    name       NVARCHAR(100) NOT NULL,
    slug       NVARCHAR(120) NOT NULL,
    created_at DATETIME2     NOT NULL CONSTRAINT df_categories_created DEFAULT SYSUTCDATETIME(),
    updated_at DATETIME2     NOT NULL CONSTRAINT df_categories_updated DEFAULT SYSUTCDATETIME(),
    deleted_at DATETIME2     NULL
);
CREATE UNIQUE INDEX uq_categories_slug ON categories (slug) WHERE deleted_at IS NULL;
CREATE INDEX idx_categories_deleted_at ON categories (deleted_at);

CREATE TABLE products (
    id          NCHAR(36)     NOT NULL PRIMARY KEY,
    category_id NCHAR(36)     NOT NULL
        CONSTRAINT fk_products_category REFERENCES categories (id),
    name        NVARCHAR(200) NOT NULL,
    slug        NVARCHAR(220) NOT NULL,
    description NVARCHAR(MAX) NOT NULL CONSTRAINT df_products_description DEFAULT N'',
    -- Money is stored as whole rupiah in an integer, never as a float.
    price       BIGINT        NOT NULL CONSTRAINT ck_products_price CHECK (price >= 0),
    -- Last line of defence against overselling: stock can never go negative.
    stock       INT           NOT NULL CONSTRAINT df_products_stock DEFAULT 0
        CONSTRAINT ck_products_stock CHECK (stock >= 0),
    created_at  DATETIME2     NOT NULL CONSTRAINT df_products_created DEFAULT SYSUTCDATETIME(),
    updated_at  DATETIME2     NOT NULL CONSTRAINT df_products_updated DEFAULT SYSUTCDATETIME(),
    deleted_at  DATETIME2     NULL
);
CREATE UNIQUE INDEX uq_products_slug ON products (slug) WHERE deleted_at IS NULL;
CREATE INDEX idx_products_category_id ON products (category_id);
CREATE INDEX idx_products_created_at ON products (created_at DESC);
CREATE INDEX idx_products_deleted_at ON products (deleted_at);
