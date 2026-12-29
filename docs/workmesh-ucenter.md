# WorkMesh 个人模型账号预开户

WorkMeshCore 在公共站点确认会员的 UCenter 身份后，以现有签名集成请求 Sub2API 预开户。Sub2API 保存本地用户，收到 UCenter 关联回执后才允许登录、创建 API Key 和使用模型。企业站点计费开户走原有的集成流程。

## 内部契约

`POST /api/v1/integrations/admin/users/ucenter-preprovision` 仅允许 `UCENTER_WORKMESH_APP_ID` 指定的已登记签名集成调用。请求包含已验证的 `global_uid`、`account_id`、`account_no` 和稳定的 `external_id`。`remote_user_id` 为 0 或已核验的历史用户编号。响应使用集成 API 的 `code=0` envelope，`data.id` 为同一个本地用户编号。重复投递复用原编号。身份冲突返回 HTTP 409 和 `UCENTER_IDENTITY_CONFLICT`，不按邮箱认领用户。

## 上线

1. 确认 A/B 使用同一生产 UCenter 身份体系，模型站配置已登记的应用、公私钥和回调。隔离环境验证数据库迁移后，先发布 Sub2API 候选并核对 API 与前端版本。已有 UCenter 开关的站点可暂时沿用首次授权后本地开户，直到预开户联动切换。
2. 在同一维护窗口启用 A 的 `SUB2API_UCENTER_ENABLED=1` 和 `SUB2API_UCENTER_PREPROVISION=1`，以及 B 的 `WORKMESH_UCENTER_AI=1` 和 `WORKMESH_UCENTER_AI_PREPROVISION=1`。B 的 API 和 Worker 都需要相同开关。A 启用预开户后，用户授权路径只解析已确认的历史映射和预开记录。用新用户走完 B 注册、A 激活、Key 申请和模型调用，再用历史账号核对原 ID、余额、订阅和 Key。
3. `SUB2API_UCENTER_DIRECT_ENABLED=1` 仅在独立入口验收开放时配置。入口为 `GET /api/v1/auth/ucenter/start`，与 B 登录后的 UCenter 回调复用同一账号解析。通用 OIDC 配置若使用同一 UCenter 签发方，入口会转到此流程，避免走通用开户。没有本地 UCenter 映射的历史账号，先经 B 的授权入口核对并补记原编号，再使用独立入口。
4. 遇到故障时停用 B 的预开户任务投递并保留已有账号和映射。对照 Worker 的 pending/review 任务与 Sub2API 本地映射决定恢复范围。对已确认的旧账号，首次经 B 授权时可按原远端编号补记关联。旧开户结果不明时需核对原记录。
