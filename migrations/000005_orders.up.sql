CREATE TABLE orders (
    id                   NCHAR(36)     NOT NULL PRIMARY KEY,
    user_id              NCHAR(36)     NOT NULL
        CONSTRAINT fk_orders_user REFERENCES users (id),
    order_number         NVARCHAR(40)  NOT NULL CONSTRAINT uq_orders_number UNIQUE,
    status               NVARCHAR(20)  NOT NULL CONSTRAINT df_orders_status DEFAULT N'PENDING'
        CONSTRAINT ck_orders_status CHECK (status IN (N'PENDING', N'PAID', N'PROCESSING', N'SHIPPED', N'COMPLETED', N'CANCELLED')),
    -- Items plus shipping fee.
    total_amount         BIGINT        NOT NULL CONSTRAINT ck_orders_total CHECK (total_amount >= 0),
    -- Copy of the delivery address at checkout: editing or deleting the
    -- saved address later never rewrites an order.
    shipping_name        NVARCHAR(100) NULL,
    shipping_phone       NVARCHAR(20)  NULL,
    shipping_address     NVARCHAR(500) NULL,
    shipping_lat         FLOAT         NULL,
    shipping_lng         FLOAT         NULL,
    shipping_distance_km DECIMAL(8, 2) NULL,
    shipping_fee         BIGINT        NOT NULL CONSTRAINT df_orders_shipping_fee DEFAULT 0
        CONSTRAINT ck_orders_shipping_fee CHECK (shipping_fee >= 0),
    -- Set by the seller when shipping, and by the buyer on receipt.
    tracking_number      NVARCHAR(50)  NULL,
    shipped_at           DATETIME2     NULL,
    completed_at         DATETIME2     NULL,
    created_at           DATETIME2     NOT NULL CONSTRAINT df_orders_created DEFAULT SYSUTCDATETIME(),
    updated_at           DATETIME2     NOT NULL CONSTRAINT df_orders_updated DEFAULT SYSUTCDATETIME()
);
CREATE INDEX idx_orders_user_created ON orders (user_id, created_at DESC);
CREATE INDEX idx_orders_status ON orders (status);

CREATE TABLE order_items (
    id           NCHAR(36)     NOT NULL PRIMARY KEY,
    order_id     NCHAR(36)     NOT NULL
        CONSTRAINT fk_order_items_order REFERENCES orders (id) ON DELETE CASCADE,
    -- Nullable so a product row can disappear without touching order history.
    product_id   NCHAR(36)     NULL
        CONSTRAINT fk_order_items_product REFERENCES products (id) ON DELETE SET NULL,
    -- Snapshot of the product at checkout time (intentional denormalization).
    product_name NVARCHAR(200) NOT NULL,
    unit_price   BIGINT        NOT NULL CONSTRAINT ck_order_items_price CHECK (unit_price >= 0),
    quantity     INT           NOT NULL CONSTRAINT ck_order_items_quantity CHECK (quantity > 0),
    subtotal     BIGINT        NOT NULL CONSTRAINT ck_order_items_subtotal CHECK (subtotal >= 0)
);
CREATE INDEX idx_order_items_order_id ON order_items (order_id);
