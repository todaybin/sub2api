-- 支付订单固定原子钱包。空目标沿用总钱包充值。
ALTER TABLE open_platform_recharge_orders
 ADD COLUMN target_merchant_id BIGINT,
 ADD COLUMN allocation_pending BOOLEAN NOT NULL DEFAULT false,
 ADD CONSTRAINT open_platform_recharge_target FOREIGN KEY (app_id,target_merchant_id)
 REFERENCES open_platform_merchants(app_id,id);
CREATE INDEX open_platform_pending_allocations ON open_platform_recharge_orders(app_id,target_merchant_id,order_id) WHERE allocation_pending;
