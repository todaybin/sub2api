# 开通应用与签发密钥

## 商城店主授权

在商家后台「AI 助手设置」选择「使用 ZoomTK 授权登录」。确认当前店铺与 AI 账号后，可授权商城管理本人名下的应用、密钥、账单、回调及子商户积分。授权最长一小时，退出商家后台后需重新授权。选择已开通的 `shared` 应用并绑定，商城服务端将自动签发运行密钥。解除管理授权后，已启用的服务继续运行。要停用服务，请关闭对应的使用模式。

## 注册并申请应用

1. 在 [ZoomTK 开发平台](https://platform.zoomtk.com/page/developer-platform.html#register) 注册或登录。若页面提示授权，进入 AI 控制台并用同一账号确认关联。已有 AI 账号将核对历史编号，冲突时请联系平台核对。进入「模型应用」提交申请。审核通过后，进入开发者控制台管理密钥。要为你的网站添加「使用 ZoomTK 登录」，请阅读[登录接入指南](https://platform.zoomtk.com/page/developer-docs/platform/quick-start)。
2. 用用户登录凭据调用 `GET /api/v1/user/open-platform/applications` 查看自己的应用，或 `POST` 同一路径申请。提交 `name`、`purpose` 和固定的钱包模式 `shared` 或 `merchant`。管理员审批后开通，也可直接创建应用。
3. 使用用户登录凭据，通过 `GET/POST /api/v1/user/open-platform/applications/{app_id}/keys` 查询和签发应用密钥。签发提交 `name` 和 `scopes`，例如 `{"name":"商店服务端","scopes":["app:read","recharge","inference","usage:read"]}`。明文只显示一次。通过 `DELETE /api/v1/user/open-platform/applications/{app_id}/keys/{key_id}` 吊销。
4. 应用密钥带 `app:read` 时可查询 `GET /api/v1/open-platform/inference-group`，返回绑定分组的 `id`、`name` 和 `platform`。尚未配置时 `data` 为 `null`。使用 `inference` 权限调用 `GET /v1/models`。子商户模式按模型请求规则提供已启用的子商户标识。个人 API Key 的 `GET /api/v1/groups/available` 使用用户登录凭据，用于查询个人分组。
5. 套餐维护、应用审批、分组绑定和退款使用管理员权限。第三方服务端持有应用密钥，浏览器付款使用订单收银台票据。

## 凭据与权限

| 凭据 | 使用位置 | 可执行操作 |
| --- | --- | --- |
| 平台用户登录凭据 | 用户中心及 `/api/v1/user/open-platform` | 申请并管理自己的应用，签发和吊销应用密钥，查看可绑定的直推用户 |
| 应用密钥 | 第三方服务端 | 按密钥权限查询本应用、调用推理、创建充值订单、查账与管理子商户 |
| 第三方专用账号密钥 | 模型客户端或服务端 | 调用应用专属积分分组的模型，消费本账号可用积分 |
| 订单收银台票据 | 付款页面 | 查看并支付当前订单 |
| 回调密钥 | 第三方回调接收服务端 | 验证计费事件签名 |

套餐上架、应用审批、模型分组绑定和退款需要管理员操作。

## 准备环境变量

在第三方服务端设置站点地址和应用密钥。下列命令适用于 Bash。请填写刚签发的真实密钥，妥善保管密钥。

```bash
export BASE_URL="https://ai.zoomtk.com"
read -rs APP_KEY
export APP_KEY

curl "$BASE_URL/api/v1/open-platform/inference-group" \
  -H "Authorization: Bearer $APP_KEY"
curl "$BASE_URL/v1/models" \
  -H "Authorization: Bearer $APP_KEY"
```

子商户模式下，为适用的模型请求加上已绑定的 `X-External-User-Id`。如需为第三方客户开设独立账号，请按[第三方专用账号](./accounts.md)签发账号密钥。取得模型 ID 后，从[模型调用示例](./inference.md)发起第一笔请求。通过[套餐与支付](./payment.md)给应用补充积分。
