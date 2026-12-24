-- 第三方专用账号使用现有子钱包，不建立本站用户或登录身份。
ALTER TABLE open_platform_merchants
    ADD COLUMN IF NOT EXISTS account_type TEXT NOT NULL DEFAULT 'linked_user',
    ALTER COLUMN user_id DROP NOT NULL,
    ALTER COLUMN inviter_id DROP NOT NULL;

DO $$
BEGIN
    ALTER TABLE open_platform_merchants ADD CONSTRAINT open_platform_merchant_identity_check CHECK (
        (account_type = 'linked_user' AND user_id IS NOT NULL AND inviter_id IS NOT NULL)
        OR (account_type = 'external' AND user_id IS NULL AND inviter_id IS NULL)
    );
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;

ALTER TABLE open_platform_keys
    ADD COLUMN IF NOT EXISTS merchant_id BIGINT,
    ADD COLUMN IF NOT EXISTS group_id BIGINT REFERENCES groups(id);

DO $$
BEGIN
    ALTER TABLE open_platform_keys
        ADD CONSTRAINT open_platform_key_merchant_fk FOREIGN KEY (app_id, merchant_id)
        REFERENCES open_platform_merchants(app_id, id);
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;

DO $$
BEGIN
    ALTER TABLE open_platform_keys ADD CONSTRAINT open_platform_key_account_scope_check
        CHECK ((merchant_id IS NULL AND group_id IS NULL) OR
            (merchant_id IS NOT NULL AND group_id IS NOT NULL AND scopes = 'inference'));
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;

CREATE INDEX IF NOT EXISTS open_platform_external_accounts_idx
    ON open_platform_merchants (app_id, id DESC) WHERE account_type='external';
CREATE UNIQUE INDEX IF NOT EXISTS open_platform_account_key_name_idx
    ON open_platform_keys (app_id, merchant_id, name) WHERE merchant_id IS NOT NULL;
