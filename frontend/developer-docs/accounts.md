# 第三方专用账号

第三方平台可以用 `merchant` 应用为自己的客户开设专用账号。客户在第三方平台完成登录，开户时只传业务用户标识。账号只有该应用内的积分钱包和模型密钥。

- 已注册的本站直推用户仍通过 `POST /users` 绑定，并沿用直推子商户钱包。
- `shared` 应用从总钱包扣款。第三方服务端通过 `X-External-User-Id` 区分客户用量，开户和独立钱包适用于 `merchant` 应用。

## 已登录会员的服务端接入

每个应用为每名会员生成独立的随机 UUID v4，先持久化再调用 `POST /accounts`。网络重试沿用原编号。保存响应的 `id` 作为 `merchant_id`。会员编号和钱包目标都由第三方后端从登录身份取得。

会员尚未关联统一账号时，可信后端可使用同时拥有 `inference` 和 `merchants:manage` 的应用密钥，发送 `X-Open-Platform-Account: external`。查询模型时只需该头和 Bearer 凭据。推理还需 `X-External-User-Id` 指定原 UUID。每轮可另传 `X-External-Request-Id`，使用 1 到 64 个英文字母、数字、下划线或短横线，在用量与事件的 `metadata.external_request_id` 中核对。余额不足不会转扣总钱包。

## 关联统一账号和可撤销委托

下面的管理请求均以 `/api/v1/open-platform` 为前缀，后台使用具有 `merchants:manage` 权限的应用密钥。Platform 的登录、管理授权与模型调用各自使用独立凭据。

1. 第三方后端验证会员会话，向 `POST /wallet-links` 提交 `merchant_id`、`external_user_id`、`delegated`。只关联钱包时传 `false`。需要用户授权后端使用该子钱包时传 `true`。
2. 把用户引导至 `https://ai.zoomtk.com/open-platform/wallets#<ticket>`。用户登录统一账号，核对应用，委托调用时自行填写累计积分上限。请在发起后 10 分钟内完成确认。
3. 用户将一次性关联码粘贴回原应用。后端再次验证登录会员，向 `POST /wallet-links/complete` 提交第 1 步相同的字段及 `code`。成功返回统一账号号 `account_no`。同一统一账号在同一应用仅能关联一个钱包。原钱包归属与余额保持不变。
4. 委托授权额外返回 `access_token`、`refresh_token`、`access_until`、`expires_at`。仅在后端加密保存。访问令牌最长 15 分钟。后端以应用密钥向 `POST /wallet-links/refresh` 提交 `refresh_token` 并原子替换两枚令牌。刷新不会延长 30 天授权期限。
5. 第三方后端将短期令牌放入 `Authorization: Bearer <access_token>`，直连以下接口。无需传会员标识或账户类型。用户可在「应用钱包」撤销授权。达到限额、授权过期或撤销后需要重新确认。首次委托后，该钱包不能再由应用密钥或原账号密钥直接推理。仅关联钱包的会员仍按原应用模式使用。

| 方法与路径 | 允许范围 |
| --- | --- |
| GET /v1/models | 本应用绑定的模型分组 |
| POST /v1/chat/completions、POST /v1/responses | 支持 `stream: true`，由该子钱包支付 |
| GET /api/v1/open-platform/my-wallet | 仅查看授权钱包 |
| GET /api/v1/open-platform/my-usage | 仅查看本应用该钱包用量，支持 `before` 游标 |

应用本身需要开通 `inference` 和 `usage:read` 对应权限。请勿把应用密钥、刷新令牌、授权码或收银台票据写入日志。

## 查询分组并开户

此页管理接口的前缀为 `/api/v1/open-platform`，使用应用密钥。应用须先开通，由应用所有者选择已获授权的专属分组。该分组须启用积分计费、处于正常状态，且为标准分组。`GET /account-groups` 返回可用分组的 `id`、`name` 和 `platform`。当前应用的绑定分组不符合条件时返回空列表。模型请求只在密钥绑定的分组内路由。

应用密钥需要 `merchants:manage` 权限。可先只传 `external_user_id` 开户，再签发模型密钥，也可在同一个请求中完成。以下示例使用查询返回的分组 ID。

```bash
curl "$BASE_URL/api/v1/open-platform/account-groups" \
  -H "Authorization: Bearer $APP_KEY"

curl -X POST "$BASE_URL/api/v1/open-platform/accounts" \
  -H "Authorization: Bearer $APP_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"external_user_id":"客户-001","api_key":{"name":"客户-001-推理","group_id":12}}'
```

`data.id` 是应用内账号 ID。账号编号也作为账单筛选的 `merchant_id`。`external_user_id` 采用原始字符串，保留 Unicode 和空格，在同一应用内与已有直推子商户共用唯一标识空间。重复提交同一标识返回该专用账号。开户附带的密钥签发失败时，事务会回滚。

`data.api_key.secret` 仅在首次签发时返回。重试同一账号、同一名称和分组时返回密钥记录。需要补签时用新名称创建，再吊销旧密钥。分组更改后，可用 `PUT /accounts/{merchant_id}/keys/{key_id}/group` 重新绑定。分组校验失败返回 `GROUP_NOT_ALLOWED`。

## 划拨积分并调用模型

套餐订单的积分记入应用总钱包。使用带 `points:transfer` 权限的应用密钥划拨，下面以账号 ID `25` 为例。

```bash
curl -X POST "$BASE_URL/api/v1/open-platform/accounts/25/allocate" \
  -H "Authorization: Bearer $APP_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"merchant_transfer_no":"transfer-001","points":"100"}'

curl "$BASE_URL/v1/models" \
  -H "Authorization: Bearer $ACCOUNT_KEY"
```

模型调用使用账号密钥，平台自动记录所属账号的原始标识。若设置 `X-External-User-Id`，它必须匹配开户时的标识。账号密钥只接受模型接口及其任务查询。它无法取得本站登录会话，也无法管理应用、下单充值、划拨或查账。

扣费从该账号的钱包结算。总钱包积分不足时划拨失败。账号可用积分不足时请求无法结算。收回接口只允许把未冻结的可用积分转回该应用总钱包。划拨和收回均以当前应用内唯一的 `merchant_transfer_no` 幂等执行。

## 管理账号和核对账单

用 `GET /accounts` 列出账号，使用 `PATCH /accounts/{merchant_id}` 提交 `{"enabled":false}` 停用。停用立即影响后续鉴权。已受理的异步任务按原钱包完成结算，历史流水可查。通过 `DELETE /accounts/{merchant_id}/keys/{key_id}` 吊销单个密钥。

使用有 `usage:read` 权限的应用密钥查询 `GET /usage?wallet_type=merchant&merchant_id=25`，或对 `GET /usage/summary` 使用同样的条件。新生成的 `usage.settled` 事件带有 `wallet_type`。子商户和第三方专用账号账单均返回 `merchant_id`，可配合原始的 `external_user_id` 对账。

所有管理接口和权限见[完整接口清单](./endpoints.md#application)。
