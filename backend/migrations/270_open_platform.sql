CREATE TABLE open_platform_applications (
    id BIGSERIAL PRIMARY KEY,
    owner_id BIGINT NOT NULL REFERENCES users(id),
    inference_key_id BIGINT UNIQUE REFERENCES api_keys(id) ON DELETE SET NULL,
    name VARCHAR(100) NOT NULL,
    purpose VARCHAR(500) NOT NULL DEFAULT '',
    mode TEXT NOT NULL CHECK (mode IN ('shared', 'merchant')),
    status TEXT NOT NULL CHECK (status IN ('pending', 'active', 'rejected', 'disabled')),
    review_reason VARCHAR(500) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX open_platform_owner_idx ON open_platform_applications (owner_id, id DESC);

CREATE TABLE open_platform_keys (
    id BIGSERIAL PRIMARY KEY,
    app_id BIGINT NOT NULL REFERENCES open_platform_applications(id),
    name VARCHAR(100) NOT NULL,
    key_hash TEXT NOT NULL UNIQUE,
    scopes TEXT NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX open_platform_keys_app_idx ON open_platform_keys (app_id, id DESC);

CREATE TABLE open_platform_merchants (
    id BIGSERIAL PRIMARY KEY,
    app_id BIGINT NOT NULL REFERENCES open_platform_applications(id),
    user_id BIGINT NOT NULL REFERENCES users(id),
    inviter_id BIGINT NOT NULL REFERENCES users(id),
    external_user_id TEXT COLLATE "C" NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT true,
    UNIQUE (app_id, user_id),
    UNIQUE (app_id, external_user_id),
    UNIQUE (app_id, id)
);

CREATE TABLE open_platform_wallets (
    id BIGSERIAL PRIMARY KEY,
    app_id BIGINT NOT NULL REFERENCES open_platform_applications(id),
    merchant_id BIGINT,
    balance NUMERIC(24,8) NOT NULL DEFAULT 0,
    reserved NUMERIC(24,8) NOT NULL DEFAULT 0,
    CHECK (balance >= reserved AND reserved >= 0),
    FOREIGN KEY (app_id, merchant_id) REFERENCES open_platform_merchants(app_id, id),
    UNIQUE (app_id, id),
    UNIQUE NULLS NOT DISTINCT (app_id, merchant_id)
);

CREATE TABLE open_platform_transfers (
    id BIGSERIAL PRIMARY KEY,
    app_id BIGINT NOT NULL REFERENCES open_platform_applications(id),
    merchant_id BIGINT NOT NULL,
    merchant_transfer_no TEXT COLLATE "C" NOT NULL,
    direction TEXT NOT NULL CHECK (direction IN ('allocate', 'reclaim')),
    amount NUMERIC(24,8) NOT NULL CHECK (amount > 0),
    result JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (app_id, merchant_id) REFERENCES open_platform_merchants(app_id, id),
    UNIQUE (app_id, merchant_transfer_no)
);

CREATE TABLE open_platform_recharge_packages (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(100) NOT NULL,
    price NUMERIC(16,2) NOT NULL CHECK (price > 0),
    currency VARCHAR(3) NOT NULL,
    points NUMERIC(24,8) NOT NULL CHECK (points > 0),
    sort_order INTEGER NOT NULL DEFAULT 0,
    enabled BOOLEAN NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE open_platform_recharge_orders (
    order_id BIGINT PRIMARY KEY REFERENCES payment_orders(id),
    app_id BIGINT NOT NULL REFERENCES open_platform_applications(id),
    package_id BIGINT NOT NULL REFERENCES open_platform_recharge_packages(id),
    package_name VARCHAR(100) NOT NULL,
    merchant_order_no TEXT COLLATE "C" NOT NULL,
    external_user_id TEXT COLLATE "C",
    currency VARCHAR(3) NOT NULL,
    points NUMERIC(24,8) NOT NULL CHECK (points > 0),
    credited_at TIMESTAMPTZ,
    checkout TEXT,
    checkout_mode TEXT CHECK (checkout_mode IN ('jsapi','native')),
    checkout_payer_hash TEXT,
    site_origin TEXT NOT NULL,
    checkout_lease_expires_at TIMESTAMPTZ DEFAULT now()+interval '90 seconds',
    refund_held BOOLEAN NOT NULL DEFAULT false,
    UNIQUE (app_id, merchant_order_no)
);

CREATE TABLE open_platform_webhooks (
    app_id BIGINT PRIMARY KEY REFERENCES open_platform_applications(id),
    url TEXT NOT NULL,
    enabled BOOLEAN NOT NULL,
    secret TEXT NOT NULL,
    version BIGINT NOT NULL DEFAULT 1
);

CREATE TABLE open_platform_events (
    id BIGSERIAL PRIMARY KEY,
    app_id BIGINT NOT NULL REFERENCES open_platform_applications(id),
    event_type TEXT NOT NULL,
    data JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (app_id, id)
);

CREATE TABLE open_platform_deliveries (
    event_id BIGINT PRIMARY KEY,
    app_id BIGINT NOT NULL REFERENCES open_platform_applications(id),
    version BIGINT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 20),
    next_attempt_at TIMESTAMPTZ DEFAULT now(),
    last_attempt_at TIMESTAMPTZ,
    last_outcome TEXT NOT NULL DEFAULT '',
    lease_owner TEXT,
    lease_expires_at TIMESTAMPTZ,
    FOREIGN KEY (app_id, event_id) REFERENCES open_platform_events(app_id, id)
);
CREATE INDEX open_platform_delivery_due_idx ON open_platform_deliveries(next_attempt_at, event_id) WHERE status='pending';
CREATE INDEX open_platform_delivery_app_idx ON open_platform_deliveries(app_id,event_id DESC);

CREATE TABLE open_platform_ledger (
    id BIGSERIAL PRIMARY KEY,
    app_id BIGINT NOT NULL,
    wallet_id BIGINT NOT NULL,
    kind TEXT NOT NULL,
    reference_id TEXT NOT NULL,
    amount NUMERIC(24,8) NOT NULL,
    balance_after NUMERIC(24,8) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (app_id, wallet_id) REFERENCES open_platform_wallets(app_id, id),
    UNIQUE (wallet_id, kind, reference_id)
);
CREATE INDEX open_platform_ledger_wallet_idx ON open_platform_ledger (app_id, wallet_id, id DESC);

ALTER TABLE points_reservations ADD COLUMN open_platform_app_id BIGINT;
ALTER TABLE points_reservations ADD COLUMN open_platform_wallet_id BIGINT;
ALTER TABLE points_reservations ADD COLUMN external_user_id TEXT COLLATE "C";
ALTER TABLE points_reservations ADD CONSTRAINT points_reservations_open_platform_wallet_fk
    FOREIGN KEY (open_platform_app_id, open_platform_wallet_id) REFERENCES open_platform_wallets(app_id,id);

ALTER TABLE speech_sessions ADD COLUMN open_platform_scope JSONB;
ALTER TABLE batch_image_jobs ADD COLUMN open_platform_scope JSONB;
ALTER TABLE gemini_cached_contents ADD COLUMN open_platform_app_id BIGINT;
ALTER TABLE gemini_cached_contents ADD COLUMN open_platform_wallet_id BIGINT;
ALTER TABLE gemini_cached_contents ADD COLUMN external_user_id TEXT COLLATE "C";
ALTER TABLE gemini_cached_contents ADD FOREIGN KEY (open_platform_app_id,open_platform_wallet_id)
    REFERENCES open_platform_wallets(app_id,id);

CREATE TABLE open_platform_batch_holds (
 batch_id TEXT PRIMARY KEY REFERENCES batch_image_jobs(batch_id),
 app_id BIGINT NOT NULL,
 wallet_id BIGINT NOT NULL,
 amount NUMERIC(24,8) NOT NULL CHECK(amount>=0),
 points_per_unit NUMERIC(24,8) NOT NULL CHECK(points_per_unit>0),
 state TEXT NOT NULL CHECK(state IN ('reserved','captured','released')),
 FOREIGN KEY(app_id,wallet_id) REFERENCES open_platform_wallets(app_id,id)
);

ALTER TABLE open_platform_recharge_orders ADD COLUMN refund_query_due_at TIMESTAMPTZ;
CREATE INDEX open_platform_refund_due_idx ON open_platform_recharge_orders(refund_query_due_at) WHERE refund_held;

CREATE TABLE open_platform_video_tasks (
 reservation_id TEXT PRIMARY KEY REFERENCES points_reservations(id),
 app_id BIGINT NOT NULL,
 wallet_id BIGINT NOT NULL,
 external_user_id TEXT COLLATE "C" NOT NULL,
 task_id TEXT,
 account_id BIGINT NOT NULL REFERENCES accounts(id),
 snapshot JSONB NOT NULL,
 reconciliation JSONB NOT NULL DEFAULT '{}',
 state TEXT NOT NULL DEFAULT 'submitting' CHECK(state IN ('submitting','active','settled','failed')),
 next_poll_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 FOREIGN KEY(app_id,wallet_id) REFERENCES open_platform_wallets(app_id,id),
 UNIQUE(app_id,task_id)
);
CREATE INDEX open_platform_video_due_idx ON open_platform_video_tasks(next_poll_at) WHERE state='active';

CREATE TABLE open_platform_live_sessions (
 reservation_id TEXT PRIMARY KEY REFERENCES points_reservations(id),
 snapshot JSONB NOT NULL,
 started_at TIMESTAMPTZ NOT NULL,
 observed_at TIMESTAMPTZ NOT NULL,
 expires_at TIMESTAMPTZ NOT NULL,
 ended_at TIMESTAMPTZ,
 due_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 settled BOOLEAN NOT NULL DEFAULT false
);
CREATE INDEX open_platform_live_due_idx ON open_platform_live_sessions(due_at) WHERE NOT settled;

CREATE TABLE open_platform_usage (
    id BIGSERIAL PRIMARY KEY,
    app_id BIGINT NOT NULL,
    wallet_id BIGINT NOT NULL,
    external_user_id TEXT COLLATE "C",
    request_id TEXT NOT NULL,
    model TEXT NOT NULL,
    input_tokens INTEGER NOT NULL,
    output_tokens INTEGER NOT NULL,
    media_type TEXT NOT NULL DEFAULT '',
    image_count INTEGER NOT NULL DEFAULT 0,
    metadata JSONB NOT NULL DEFAULT '{}',
    points NUMERIC(24,8) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (app_id, wallet_id) REFERENCES open_platform_wallets(app_id,id)
);
CREATE INDEX open_platform_usage_app_idx ON open_platform_usage (app_id,id DESC);
CREATE INDEX open_platform_usage_external_idx ON open_platform_usage (app_id,external_user_id,id DESC);
