-- 个人套餐订单仅关联付款账号，金额、渠道和付款状态以支付订单为准。
CREATE TABLE IF NOT EXISTS personal_points_orders (
    order_id BIGINT PRIMARY KEY REFERENCES payment_orders(id),
    owner_id BIGINT NOT NULL REFERENCES users(id),
    request_no VARCHAR(64) NOT NULL,
    package_id BIGINT NOT NULL,
    package_name TEXT NOT NULL,
    points NUMERIC(20,8) NOT NULL CHECK (points > 0),
    credited_at TIMESTAMPTZ,
    refund_held BOOLEAN NOT NULL DEFAULT FALSE,
    refund_query_due_at TIMESTAMPTZ,
    refunded_at TIMESTAMPTZ,
    UNIQUE(owner_id,request_no)
);
CREATE INDEX IF NOT EXISTS personal_points_history ON personal_points_orders(owner_id, order_id DESC);
CREATE INDEX IF NOT EXISTS personal_points_refunds ON personal_points_orders(refund_query_due_at) WHERE refund_held;
