-- 应用权限为所有运行密钥的权限上限，旧密钥继续按原授权鉴权。
ALTER TABLE open_platform_applications
 ADD COLUMN permissions TEXT NOT NULL DEFAULT 'app:read,inference,recharge,merchants:manage,points:transfer,usage:read,webhook:manage',
 ADD COLUMN version BIGINT NOT NULL DEFAULT 1,
 ADD COLUMN source_client VARCHAR(64) NOT NULL DEFAULT '',
 ADD COLUMN creation_id VARCHAR(128),
 ADD COLUMN creation_hash TEXT;
CREATE UNIQUE INDEX open_platform_creation_once ON open_platform_applications(owner_id,source_client,creation_id);
ALTER TABLE open_platform_keys
 ADD COLUMN masked_key TEXT NOT NULL DEFAULT '',
 ADD COLUMN secret_ciphertext TEXT,
 ADD COLUMN encryption_version SMALLINT;
