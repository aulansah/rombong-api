-- Saved delivery addresses, with a point picked on the map.
CREATE TABLE addresses (
    id             NCHAR(36)     NOT NULL PRIMARY KEY,
    user_id        NCHAR(36)     NOT NULL
        CONSTRAINT fk_addresses_user REFERENCES users (id) ON DELETE CASCADE,
    label          NVARCHAR(30)  NOT NULL,
    recipient_name NVARCHAR(100) NOT NULL,
    phone          NVARCHAR(20)  NOT NULL,
    address_line   NVARCHAR(300) NOT NULL,
    city           NVARCHAR(100) NOT NULL,
    postal_code    NVARCHAR(10)  NOT NULL CONSTRAINT df_addresses_postal DEFAULT N'',
    notes          NVARCHAR(200) NOT NULL CONSTRAINT df_addresses_notes DEFAULT N'',
    latitude       FLOAT         NOT NULL CONSTRAINT ck_addresses_lat CHECK (latitude BETWEEN -90 AND 90),
    longitude      FLOAT         NOT NULL CONSTRAINT ck_addresses_lng CHECK (longitude BETWEEN -180 AND 180),
    is_default     BIT           NOT NULL CONSTRAINT df_addresses_default DEFAULT 0,
    created_at     DATETIME2     NOT NULL CONSTRAINT df_addresses_created DEFAULT SYSUTCDATETIME(),
    updated_at     DATETIME2     NOT NULL CONSTRAINT df_addresses_updated DEFAULT SYSUTCDATETIME()
);
CREATE INDEX idx_addresses_user ON addresses (user_id);
-- At most one default address per user, enforced by the database.
CREATE UNIQUE INDEX uq_addresses_default ON addresses (user_id) WHERE is_default = 1;
