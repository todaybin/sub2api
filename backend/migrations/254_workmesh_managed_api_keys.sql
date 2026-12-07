ALTER TABLE api_keys ADD COLUMN IF NOT EXISTS managed_integration_app_id TEXT;

COMMENT ON COLUMN api_keys.managed_integration_app_id IS '通过已认证的集成管理入口创建的密钥来源';

CREATE INDEX IF NOT EXISTS api_keys_managed_integration_user_idx
  ON api_keys (user_id, managed_integration_app_id, id DESC)
  WHERE deleted_at IS NULL AND managed_integration_app_id IS NOT NULL;
