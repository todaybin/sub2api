# 套餐、支付二维码与到账

## 从在售套餐创建订单

管理员可在系统支付设置开启「仅允许接口下单」。开启后，第三方服务端必须使用有 `recharge` 权限的应用密钥创建订单。用户中心仍可查询已有订单，付款人可继续使用已生成的收银台。个人充值、订阅购买和登录会话创建订单会返回 HTTP 403，业务原因是 `PAYMENT_API_ONLY`。

应用详情的「支付信息」显示当前在售套餐、可用渠道及调用示例。第三方服务端调用应用接口时发送 `Authorization: Bearer <应用密钥>`，充值接口要求 `recharge` 权限。

| 步骤 | 方法及路径（前缀 `/api/v1/open-platform`） | 关键字段 |
| --- | --- | --- |
| 查后台上架套餐 | `GET /recharge-packages?offset=0` | 套餐 `id`、`price`、`points`，金额单位为人民币元 |
| 查套餐可用渠道 | `GET /payment-methods?package_id=12` | 使用返回的 `payment_method`，空列表表示当前金额暂无可用渠道 |
| 创建充值订单 | `POST /recharge-orders` | 提交 `merchant_order_no`、`package_id`、`payment_method`，可选原始 `external_user_id` |
| 获取本单支付信息 | `POST /public/checkout/resolve` | 提交收银台 URL 中的 `ticket`，无需登录 |
| 确认实付与到账 | `GET /recharge-orders/{order_id}` | `pay_amount`、`status`、`credited_at`；需要主动查渠道时调用 `POST /recharge-orders/{order_id}/verify` |

```bash
curl "$BASE_URL/api/v1/open-platform/recharge-packages" \
  -H "Authorization: Bearer $APP_KEY"
curl "$BASE_URL/api/v1/open-platform/payment-methods?package_id=12" \
  -H "Authorization: Bearer $APP_KEY"
curl -X POST "$BASE_URL/api/v1/open-platform/recharge-orders" \
  -H "Authorization: Bearer $APP_KEY" -H "Content-Type: application/json" \
  -d '{"merchant_order_no":"shop-001","package_id":12,"payment_method":"wxpay","external_user_id":"客户-001"}'
```

示例使用套餐 12 和微信支付，请替换成查询结果。管理员上架的 **10.00 元 / 1,000 积分** 套餐实付 **10.00 元**，无换算和平台充值手续费。订单保存金额和积分快照。请求按同一应用内的 `merchant_order_no` 重试，原参数返回原订单，改参数返回 HTTP 409。订单过期后使用新单号重新下单。

将响应中的 `data.checkout_url` 按本站基地址解析后发给付款人。付款人无需在开放平台注册或登录。使用自己的扫码页面时，可从本单 `checkout_url` 提取 `ticket` 并查询订单支付信息。

```bash
curl -X POST "$BASE_URL/api/v1/open-platform/public/checkout/resolve" \
  -H 'Content-Type: application/json' -d '{"ticket":"<本单收银台票据>"}'
```

收到 `data.payment.qr_code` 时将其渲染成二维码。有 `payment.pay_url` 时打开支付链接，微信授权等流程使用平台托管收银台。前端只处理本订单的支付展示，应用密钥留在第三方服务端。若第三方页面与收银台不同源，可由第三方服务端请求票据接口，再转交本次支付所需信息。

查单示例。获得 `COMPLETED` 且 `credited_at` 有值时，订单积分已进应用总账户。也可处理 `recharge.credited` 回调。

```bash
curl "$BASE_URL/api/v1/open-platform/recharge-orders/$ORDER_ID" \
  -H "Authorization: Bearer $APP_KEY"
```

状态依次可能为 `PENDING`、`PAID`、`RECHARGING`、`COMPLETED`。取消或超时为 `CANCELLED`、`EXPIRED`。入账失败可由管理员重试。整单退款冻结应用总钱包对应的可用积分，渠道退款确认后扣回。渠道结果未明确期间保持冻结并查询确认。

## 微信内付款

微信内打开收银台时，返回中的 `oauth_url` 用于进入付款授权。授权完成后使用原订单票据和 `wechat_resume_token` 继续请求收银台。桌面浏览器可展示支付二维码。平台托管收银台会自动处理这些步骤，第三方直接打开创建订单返回的 `checkout_url` 即可。
