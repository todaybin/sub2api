-- 主账号结算仅记用量，不创建或扣减应用总钱包。
ALTER TABLE open_platform_usage ALTER COLUMN wallet_id DROP NOT NULL;
ALTER TABLE open_platform_usage ADD CONSTRAINT owner_usage_app_fk FOREIGN KEY(app_id) REFERENCES open_platform_applications(id);
CREATE UNIQUE INDEX owner_usage_request ON open_platform_usage(app_id, request_id) WHERE wallet_id IS NULL;
CREATE INDEX owner_usage_external ON open_platform_usage(app_id,external_user_id,id DESC) WHERE wallet_id IS NULL;
CREATE TABLE open_platform_owner_allocations (
 id BIGINT PRIMARY KEY DEFAULT nextval('open_platform_transfers_id_seq'), app_id BIGINT NOT NULL REFERENCES open_platform_applications(id),
 owner_id BIGINT NOT NULL REFERENCES users(id), merchant_id BIGINT NOT NULL REFERENCES open_platform_merchants(id),
 transfer_no TEXT NOT NULL, amount NUMERIC(20,8) NOT NULL CHECK(amount>0),
 status TEXT NOT NULL CHECK(status IN ('allocated','cancelled')),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(), UNIQUE(app_id,transfer_no)
);
