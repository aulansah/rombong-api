CREATE TABLE carts (
    id         NCHAR(36) NOT NULL PRIMARY KEY,
    user_id    NCHAR(36) NOT NULL,
    created_at DATETIME2 NOT NULL CONSTRAINT df_carts_created DEFAULT SYSUTCDATETIME(),
    updated_at DATETIME2 NOT NULL CONSTRAINT df_carts_updated DEFAULT SYSUTCDATETIME(),
    -- One cart per user.
    CONSTRAINT uq_carts_user UNIQUE (user_id),
    CONSTRAINT fk_carts_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
);

CREATE TABLE cart_items (
    id         NCHAR(36) NOT NULL PRIMARY KEY,
    cart_id    NCHAR(36) NOT NULL
        CONSTRAINT fk_cart_items_cart REFERENCES carts (id) ON DELETE CASCADE,
    product_id NCHAR(36) NOT NULL
        CONSTRAINT fk_cart_items_product REFERENCES products (id) ON DELETE CASCADE,
    quantity   INT       NOT NULL CONSTRAINT ck_cart_items_quantity CHECK (quantity > 0),
    created_at DATETIME2 NOT NULL CONSTRAINT df_cart_items_created DEFAULT SYSUTCDATETIME(),
    updated_at DATETIME2 NOT NULL CONSTRAINT df_cart_items_updated DEFAULT SYSUTCDATETIME(),
    CONSTRAINT uq_cart_items_cart_product UNIQUE (cart_id, product_id)
);
