CREATE TABLE workmesh_smart_routing_bindings (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    default_key_id BIGINT NOT NULL REFERENCES api_keys(id) ON DELETE CASCADE,
    integration_app_id TEXT NOT NULL,
    PRIMARY KEY (user_id, integration_app_id)
);

CREATE INDEX workmesh_smart_routing_default_key_idx ON workmesh_smart_routing_bindings (default_key_id);

COMMENT ON TABLE workmesh_smart_routing_bindings IS '经签名核验的 WorkMesh 用户和默认 Key 专属路由绑定';
COMMENT ON COLUMN workmesh_smart_routing_bindings.user_id IS 'Sub2API 个人账号 ID';
COMMENT ON COLUMN workmesh_smart_routing_bindings.default_key_id IS '通过归属和指纹校验的默认执行 Key ID';
COMMENT ON COLUMN workmesh_smart_routing_bindings.integration_app_id IS '创建绑定的签名集成 AppID';
