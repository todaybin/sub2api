-- 每个正式或测试身份空间独立部署，一个本地个人账号只能归属一个全网身份。
CREATE INDEX IF NOT EXISTS users_ucenter_external ON users (external_id) WHERE external_id <> '';
CREATE TABLE IF NOT EXISTS ucenter_user_links (
    global_uid varchar(20) PRIMARY KEY,
    account_id uuid NOT NULL UNIQUE,
    account_no varchar(10) NOT NULL,
    external_id text NOT NULL UNIQUE,
    user_id bigint UNIQUE REFERENCES users(id),
    link_id uuid UNIQUE,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','active','blocked')),
    operation_id uuid NOT NULL UNIQUE,
    accepted_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (status <> 'active' OR (user_id IS NOT NULL AND link_id IS NOT NULL))
);

CREATE TABLE IF NOT EXISTS ucenter_login_sessions (
    family text PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES users(id),
    grant_id uuid NOT NULL,
    session_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS ucenter_sessions_user ON ucenter_login_sessions(user_id);
CREATE TABLE IF NOT EXISTS ucenter_revocations (
    kind text NOT NULL,
    origin uuid NOT NULL,
    revoked_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY(kind,origin)
);
