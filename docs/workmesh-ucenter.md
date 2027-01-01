# 统一账号登录和个人模型账号

## 首次登录

启用 `SUB2API_UCENTER_ENABLED=1` 和 `SUB2API_UCENTER_DIRECT_ENABLED=1`，首次确认开户模式保持预开户开关关闭。后台 OIDC 的发行方为 `https://ucenter.zoomtk.com` 时，登录按钮接续 `/api/v1/auth/ucenter/start`。该入口固定使用授权码、PKCE、`openid member.link`、带签名的会员接口和 `/auth/ucenter/callback`。标准 OIDC 的应用级 `sub` 不能充当会员编号。业务 Secret 与通用 OIDC 客户端凭据相互独立。

配置 `SUB2API_UCENTER_APPID`、`SUB2API_UCENTER_MODE` 和只读 `SUB2API_UCENTER_KEY_FILE`。`SUB2API_UCENTER_SECRET_FILE` 指向以该应用 RSA 公钥按 OAEP SHA-256 加密的业务 Secret，指定文件时解密失败即停止。轮换签名私钥时同步重加密。禁止将业务 Secret 写入通用登录设置、日志或前端。

首次直接登录由服务端向 Platform 核验 `global_uid` 和十位 `account_no`。历史用户必须同时匹配原 Sub2API 编号和外部标识。无站点会员时可开通独立普通账号，中心回执核验后激活。后续首次关联 Platform 必须匹配同一会员、当前回执和本地用户，且平台没有其他历史账号。保留用户编号、余额、订阅、应用和 Key。冲突停止，不按邮箱认领。

完整管理员在 `GET /api/v1/admin/users` 可按 `user_id`、`app_id`、`account_no` 精确查找。应用管理页按 `owner_id`、`app_id` 筛选。统一账号仅在关联生效后显示。

## 可选的预开户模式

WorkMeshCore 在公共站点确认会员的 UCenter 身份后，以现有签名集成请求 Sub2API 预开户。Sub2API 保存本地用户，收到 UCenter 关联回执后才允许登录、创建 API Key 和使用模型。企业站点计费开户走原有的集成流程。

## 内部契约

`POST /api/v1/integrations/admin/users/ucenter-preprovision` 仅允许 `UCENTER_WORKMESH_APP_ID` 指定的已登记签名集成调用。请求包含已验证的 `global_uid`、`account_id`、`account_no` 和稳定的 `external_id`。`remote_user_id` 为 0 或已核验的历史用户编号。响应使用集成 API 的 `code=0` envelope，`data.id` 为同一个本地用户编号。重复投递复用原编号。身份冲突返回 HTTP 409 和 `UCENTER_IDENTITY_CONFLICT`，不按邮箱认领用户。

## 上线

1. 确认 A/B 使用同一生产 UCenter 身份体系，模型站配置已登记的应用、公私钥和回调。隔离环境验证数据库迁移后，先发布 Sub2API 候选并核对 API 与前端版本。已有 UCenter 开关的站点可暂时沿用首次授权后本地开户，直到预开户联动切换。
2. 在同一维护窗口启用 A 的 `SUB2API_UCENTER_ENABLED=1` 和 `SUB2API_UCENTER_PREPROVISION=1`，以及 B 的 `WORKMESH_UCENTER_AI=1` 和 `WORKMESH_UCENTER_AI_PREPROVISION=1`。B 的 API 和 Worker 都需要相同开关。A 启用预开户后，用户授权路径只解析已确认的历史映射和预开记录。用新用户走完 B 注册、A 激活、Key 申请和模型调用，再用历史账号核对原 ID、余额、订阅和 Key。
3. `SUB2API_UCENTER_DIRECT_ENABLED=1` 仅在独立入口验收开放时配置。入口为 `GET /api/v1/auth/ucenter/start`，与 B 登录后的 UCenter 回调复用同一账号解析。通用 OIDC 配置若使用同一 UCenter 签发方，入口会转到此流程，避免走通用开户。预开户模式下，尚无映射的历史账号先经 B 核对原编号。
4. 遇到故障时停用 B 的预开户任务投递并保留已有账号和映射。对照 Worker 的 pending/review 任务与 Sub2API 本地映射决定恢复范围。对已确认的旧账号，首次经 B 授权时可按原远端编号补记关联。旧开户结果不明时需核对原记录。

## 店铺账号服务

本人单独确认后，店铺后端使用账号只读 Bearer 请求 `GET /api/v1/open-platform/oauth2/account`。应用管理令牌、运行 Key 和账号令牌不能互换。`app_id` 传入当前绑定应用，`before` 与 `transfer_before` 分别翻页，每次最多取 21 条，前 20 条用于展示，第 21 条仅表示还有下一页。

`account.available` 为本人扣除预留后的可用积分，`account.spent` 和 `usage` 取实际积分扣账，不含余额、订阅或应用钱包。仅本人应用返回可核对的请求编号与 `transfers` 划拨记录。商城按本店应用与请求编号或子账号编号关联本店会员。`plans` 是个人订阅，`packages` 仅用于应用钱包。跳转官方 `/purchase` 或 `/open-platform/finance` 后由本人确认，不在链接中传递凭据。

## 分站应用管理授权

用户在 Platform 确认应用管理后，服务端签名查询 `POST /api/v1/integrations/admin/users/ucenter-access`。指定 global_uid 和 account_no 时必须同时匹配。无关联时通过 `POST /api/v1/integrations/admin/users/station-link` 提交一次性 ticket、request_id、external_id、global_uid、account_no 和已核实的原 remote_user_id（新用户为 0）。模型服务以自己的签名核对当前分站会员与目标站关联，复用原用户或预留新用户，取得有效回执后激活，仅返回 id。冲突返回 409，服务不可用返回 503。此路径不创建浏览器会话或个人 Key，独立登录仍保留原验证流程。
