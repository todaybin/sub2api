-- Copyright (c) 2026 WorkMesh. 保留所有权利。

CREATE INDEX IF NOT EXISTS idx_open_platform_usage_wallet
    ON open_platform_usage(app_id, wallet_id, id DESC);

CREATE TABLE affiliate_usage_rebates (
    id BIGSERIAL PRIMARY KEY,
    request_id TEXT NOT NULL,
    api_key_id BIGINT NOT NULL,
    asset TEXT NOT NULL CHECK (asset IN ('points','balance')),
    inviter_id BIGINT NOT NULL,
    invitee_id BIGINT NOT NULL,
    charged NUMERIC(24,8) NOT NULL,
    rate NUMERIC NOT NULL,
    per_invitee_cap NUMERIC NOT NULL,
    available_at TIMESTAMPTZ NOT NULL,
    settled_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    rebate NUMERIC(24,8),
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    claimed_at TIMESTAMPTZ,
    UNIQUE (request_id, api_key_id, asset)
);
CREATE INDEX idx_affiliate_usage_pending ON affiliate_usage_rebates(next_attempt_at,id) WHERE rebate IS NULL;
CREATE INDEX idx_affiliate_usage_inviter ON affiliate_usage_rebates(inviter_id,asset,id DESC) WHERE rebate > 0;
CREATE INDEX idx_affiliate_usage_points_cap ON affiliate_usage_rebates(inviter_id,invitee_id)
    WHERE asset='points' AND rebate > 0;
ALTER TABLE user_affiliate_ledger ADD COLUMN usage_rebate_id BIGINT REFERENCES affiliate_usage_rebates(id);
CREATE UNIQUE INDEX idx_affiliate_balance_usage_rebate ON user_affiliate_ledger(usage_rebate_id) WHERE usage_rebate_id IS NOT NULL;

-- 在计费事务内按结算当时的配置和邀请关系保存返利来源。
CREATE FUNCTION enqueue_affiliate_usage_rebate(req TEXT, key_id BIGINT, asset_type TEXT, payer BIGINT, debit NUMERIC)
RETURNS VOID LANGUAGE sql AS $$
    INSERT INTO affiliate_usage_rebates
        (request_id,api_key_id,asset,inviter_id,invitee_id,charged,rate,per_invitee_cap,available_at)
    SELECT req,key_id,asset_type,inviter.user_id,invitee.user_id,round(debit,8),rules.rate,rules.cap,
           now() + make_interval(hours => rules.freeze_hours)
    FROM settings enabled
    JOIN user_affiliates invitee ON invitee.user_id=payer
    JOIN user_affiliates inviter ON inviter.user_id=invitee.inviter_id AND inviter.user_id<>invitee.user_id
    LEFT JOIN settings rate ON rate.key='affiliate_rebate_rate'
    LEFT JOIN settings duration ON duration.key='affiliate_rebate_duration_days'
    LEFT JOIN settings freeze_setting ON freeze_setting.key='affiliate_rebate_freeze_hours'
    LEFT JOIN settings cap ON cap.key=CASE WHEN asset_type='points' THEN 'affiliate_points_per_invitee_cap' ELSE 'affiliate_rebate_per_invitee_cap' END
    CROSS JOIN LATERAL (
        SELECT greatest(0,least(100,COALESCE(inviter.aff_rebate_rate_percent,
                   CASE WHEN trim(rate.value) ~ '^-?[0-9]{1,20}([.][0-9]{1,20})?$' THEN trim(rate.value)::numeric END,20))) AS rate,
               COALESCE(CASE WHEN trim(cap.value) ~ '^[0-9]{1,20}([.][0-9]{1,20})?$' THEN trim(cap.value)::numeric END,0) AS cap,
               CASE WHEN trim(freeze_setting.value) ~ '^[0-9]{1,9}$' THEN least(720,trim(freeze_setting.value)::int) ELSE 0 END AS freeze_hours,
               CASE WHEN trim(duration.value) ~ '^[0-9]{1,9}$' THEN least(3650,trim(duration.value)::int) ELSE 0 END AS duration_days
    ) rules
    WHERE debit > 0 AND rules.rate > 0 AND enabled.key='affiliate_enabled' AND enabled.value='true'
      AND (rules.duration_days=0 OR now()<=invitee.created_at + make_interval(days => rules.duration_days))
    ON CONFLICT (request_id,api_key_id,asset) DO NOTHING;
$$;

CREATE FUNCTION affiliate_personal_points_usage() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM enqueue_affiliate_usage_rebate(NEW.request_id, NEW.api_key_id, 'points', NEW.user_id, -NEW.amount);
    RETURN NEW;
END;
$$;
CREATE TRIGGER affiliate_personal_points_usage
AFTER INSERT ON points_ledger FOR EACH ROW
WHEN (NEW.kind='usage' AND NEW.amount<0 AND NEW.request_id IS NOT NULL AND NEW.api_key_id IS NOT NULL)
EXECUTE FUNCTION affiliate_personal_points_usage();

-- 开放平台流水使用实际扣费钱包。reference_id 是预扣或批量任务的唯一结算标识。
CREATE FUNCTION affiliate_application_points_usage() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE payer BIGINT;
BEGIN
    SELECT COALESCE(m.user_id,a.owner_id) INTO payer
    FROM open_platform_wallets w
    JOIN open_platform_applications a ON a.id=w.app_id
    LEFT JOIN open_platform_merchants m ON m.id=w.merchant_id AND m.app_id=w.app_id
    WHERE w.id=NEW.wallet_id AND a.id=NEW.app_id;
    PERFORM enqueue_affiliate_usage_rebate('application:' || NEW.app_id || ':' || NEW.wallet_id || ':' || NEW.reference_id, 0, 'points', payer, -NEW.amount);
    RETURN NEW;
END;
$$;
CREATE TRIGGER affiliate_application_points_usage
AFTER INSERT ON open_platform_ledger FOR EACH ROW
WHEN (NEW.kind='usage' AND NEW.amount<0)
EXECUTE FUNCTION affiliate_application_points_usage();
