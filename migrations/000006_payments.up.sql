CREATE TABLE payments (
    id              NCHAR(36)      NOT NULL PRIMARY KEY,
    order_id        NCHAR(36)      NOT NULL
        CONSTRAINT fk_payments_order REFERENCES orders (id),
    reference       NVARCHAR(40)   NOT NULL CONSTRAINT uq_payments_reference UNIQUE,
    idempotency_key NVARCHAR(100)  NOT NULL CONSTRAINT uq_payments_idempotency_key UNIQUE,
    amount          BIGINT         NOT NULL CONSTRAINT ck_payments_amount CHECK (amount >= 0),
    status          NVARCHAR(20)   NOT NULL CONSTRAINT df_payments_status DEFAULT N'PENDING'
        CONSTRAINT ck_payments_status CHECK (status IN (N'PENDING', N'SUCCESS', N'FAILED', N'EXPIRED')),
    provider        NVARCHAR(20)   NOT NULL CONSTRAINT df_payments_provider DEFAULT N'simulated'
        CONSTRAINT ck_payments_provider CHECK (provider IN (N'simulated', N'midtrans')),
    -- Midtrans Snap token and payment page.
    gateway_token   NVARCHAR(100)  NULL,
    redirect_url    NVARCHAR(1000) NULL,
    -- Simulated mode: the method the buyer picked and what to pay with it
    -- (a virtual account number, or the content of a QR code).
    method          NVARCHAR(20)   NULL,
    payment_code    NVARCHAR(120)  NULL,
    paid_at         DATETIME2      NULL,
    expires_at      DATETIME2      NOT NULL,
    created_at      DATETIME2      NOT NULL CONSTRAINT df_payments_created DEFAULT SYSUTCDATETIME(),
    updated_at      DATETIME2      NOT NULL CONSTRAINT df_payments_updated DEFAULT SYSUTCDATETIME()
);
CREATE INDEX idx_payments_order_id ON payments (order_id);
-- At most one active (PENDING) payment per order, enforced by the database.
CREATE UNIQUE INDEX uq_payments_pending_order ON payments (order_id) WHERE status = N'PENDING';
