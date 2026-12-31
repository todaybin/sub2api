-- 新应用按请求选择结算对象，旧应用保持原绑定。
ALTER TABLE open_platform_applications ADD COLUMN smart_routing BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE open_platform_keys ADD COLUMN runtime_store TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX open_platform_runtime_store_app ON open_platform_keys(app_id, runtime_store) WHERE runtime_store<>'' AND revoked_at IS NULL;
