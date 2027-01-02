-- 历史个人订单一单一份，支付金额和到账积分始终为整单合计。
ALTER TABLE personal_points_orders
    ADD COLUMN IF NOT EXISTS quantity INTEGER NOT NULL DEFAULT 1 CHECK (quantity BETWEEN 1 AND 99);
