# 第三方专用账号

第三方平台可以用 `merchant` 应用为自己的客户开设专用账号。客户在第三方平台完成登录，开户时只传业务用户标识。账号只有该应用内的积分钱包和模型密钥。

- 已注册的本站直推用户仍通过 `POST /users` 绑定，并沿用直推子商户钱包。
- `shared` 应用从总钱包扣款。第三方服务端通过 `X-External-User-Id` 区分客户用量，开户和独立钱包适用于 `merchant` 应用。

## 查询分组并开户

此页管理接口的前缀为 `/api/v1/open-platform`，使用应用密钥。应用须先开通，由管理员绑定已授权给应用所有者的专属分组。该分组须启用积分计费、处于正常状态，且为标准分组。`GET /account-groups` 返回可用分组的 `id`、`name` 和 `platform`。当前应用的绑定分组不符合条件时返回空列表。模型请求只在密钥绑定的分组内路由。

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
