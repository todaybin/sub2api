-- 外部账号归属与用户直推关系分表保存。关联不会改变钱包、所属应用或账号类型。
CREATE TABLE open_platform_wallet_links (
 app_id bigint NOT NULL, merchant_id bigint NOT NULL,
 global_uid varchar(20) NOT NULL REFERENCES ucenter_user_links(global_uid),
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(app_id,merchant_id), UNIQUE(app_id,global_uid),
 FOREIGN KEY(app_id,merchant_id) REFERENCES open_platform_merchants(app_id,id)
);
CREATE TABLE open_platform_wallet_requests (
 id bigserial PRIMARY KEY, app_id bigint NOT NULL, merchant_id bigint NOT NULL,
 ticket_hash text NOT NULL UNIQUE, code_hash text UNIQUE, delegated boolean NOT NULL,
 global_uid varchar(20) REFERENCES ucenter_user_links(global_uid),
 session_family text REFERENCES ucenter_login_sessions(family), cap numeric(24,8),
 expires_at timestamptz NOT NULL DEFAULT now()+interval '10 minutes',
 FOREIGN KEY(app_id,merchant_id) REFERENCES open_platform_merchants(app_id,id)
);
CREATE INDEX open_platform_wallet_request_expiry ON open_platform_wallet_requests(expires_at);
CREATE TABLE open_platform_wallet_grants (
 id bigserial PRIMARY KEY, app_id bigint NOT NULL, merchant_id bigint NOT NULL,
 session_family text NOT NULL REFERENCES ucenter_login_sessions(family),
 access_hash text NOT NULL UNIQUE, refresh_hash text NOT NULL UNIQUE,
 access_until timestamptz NOT NULL DEFAULT now()+interval '15 minutes',
 expires_at timestamptz NOT NULL DEFAULT now()+interval '30 days',
 revoked_at timestamptz, cap numeric(24,8) NOT NULL CHECK(cap>0),
 spent numeric(24,8) NOT NULL DEFAULT 0 CHECK(spent>=0 AND spent<=cap),
 FOREIGN KEY(app_id,merchant_id) REFERENCES open_platform_wallet_links(app_id,merchant_id)
);
CREATE INDEX open_platform_wallet_grant_history ON open_platform_wallet_grants(app_id,merchant_id);
CREATE UNIQUE INDEX open_platform_wallet_one_grant ON open_platform_wallet_grants(app_id,merchant_id) WHERE revoked_at IS NULL;
ALTER TABLE points_reservations ADD COLUMN wallet_grant_id bigint REFERENCES open_platform_wallet_grants(id);
CREATE INDEX points_reservations_wallet_grant ON points_reservations(wallet_grant_id) WHERE wallet_grant_id IS NOT NULL AND state IN ('active','pending');
