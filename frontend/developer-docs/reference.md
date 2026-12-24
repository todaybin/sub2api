# 应用接口与错误码

<a href="/developer-docs/open-platform.openapi.json" download>下载 OpenAPI JSON</a>

查看[完整接口清单](./endpoints.md)或<a href="/llms.txt">供 AI 工具读取的索引</a>。

## 地址、鉴权与响应

以当前站点为 `BASE_URL`。第三方管理接口前缀为 `/api/v1/open-platform`，使用 `Authorization: Bearer <APP_KEY>`。

管理接口成功响应为 `{"code":0,"message":"success","data":...}`。积分和金额字段使用十进制字符串。积分最多 8 位小数。模型接口遵循对应供应商协议。

业务编号使用 1 至 128 个英文字母、数字或 `_.:-`。充值传 `merchant_order_no`，划拨传 `merchant_transfer_no`，均在当前应用内唯一。重试复用业务编号和全部原参数。相同请求重放返回原结果，参数变化返回 HTTP 409。

管理列表最多返回 100 条。倒序列表传本页末项编号作为 `before`，直推候选传末项 `user_id` 为 `after`，套餐传 `offset`。用量的 `from` 为包含边界，`to` 为排除边界，使用 RFC3339 时间。

## 应用接口与密钥权限

下表均位于 `/api/v1/open-platform`。

| 方法与路径 | 权限 | 请求或结果 |
| --- | --- | --- |
| GET /app | app:read | 当前应用 |
| GET /inference-group | app:read | 当前应用已绑定的模型分组 |
| GET /wallet | app:read | balance、reserved、available |
| GET /wallet/ledger | app:read | 总钱包流水，before |
| GET /payment-methods | recharge | 查询参数 `package_id`，返回 `payment_method`、`currency` |
| GET /recharge-packages | recharge | 在售套餐，offset |
| POST /recharge-orders | recharge | merchant_order_no、package_id、payment_method，可选 external_user_id |
| GET /recharge-orders | recharge | before、merchant_order_no、package_id、status |
| GET /recharge-orders/{order_id} | recharge | 订单与 credited_at |
| POST /recharge-orders/{order_id}/verify | recharge | 主动查询渠道到账状态 |
| POST /users | merchants:manage | user_id、external_user_id |
| GET /users | merchants:manage | 已绑定子商户，before |
| GET /users/{merchant_id} | merchants:manage | 子商户详情 |
| PATCH /users/{merchant_id} | merchants:manage | enabled |
| GET /users/{merchant_id}/wallet | merchants:manage | 子商户钱包 |
| GET /users/{merchant_id}/ledger | merchants:manage | 子商户流水，before |
| POST /users/{merchant_id}/allocate | points:transfer | merchant_transfer_no、points |
| POST /users/{merchant_id}/reclaim | points:transfer | merchant_transfer_no、points |
| GET /usage | usage:read | `before`、`wallet_type`、`merchant_id`、`external_user_id`、`model`、`from`、`to` |
| GET /usage/{usage_id} | usage:read | 单条用量 |
| GET /usage/summary | usage:read | requests、input_tokens、output_tokens、points |
| GET /events | usage:read | after，返回 items、next_cursor、has_more |
| GET /billing-webhook | webhook:manage | 回调配置 |
| PUT /billing-webhook | webhook:manage | url、enabled |
| GET /billing-webhook/deliveries | webhook:manage | 投递状态与次数，before |

划拨示例为 `{"merchant_transfer_no":"allocate-001","points":"100"}`。分配和收回共用划拨编号空间。目标只能是路径中指定的当前应用子商户。

第三方专用账号的开户、状态和账号密钥接口见[第三方专用账号](./accounts.md)及[完整接口清单](./endpoints.md#application)。

单条用量包括 `usage_id`、`wallet_type`、`merchant_id`（子钱包）、`external_user_id`、`request_id`、`model`、Token 数、`media_type`、`image_count`、`metadata`、实扣 `points`、`settled_at`。语音元数据可包含实际秒数、计费秒数和起计秒数。视频元数据包含任务编号及供应商计量。

## 免登录收银台

`POST /api/v1/open-platform/public/checkout/resolve` 凭订单 `ticket` 获取支付信息。传 `verify: true` 时主动查询渠道状态。见[支付接入](./payment.md)。

## 错误处理

| HTTP 状态 | 处理方式 |
| --- | --- |
| 400 | 检查字段、积分格式或可用积分 |
| 401 | 检查应用密钥及吊销状态 |
| 403 | 检查应用审批状态、密钥权限、模型分组 |
| 404 | 检查资源归属、子商户绑定或调用标识 |
| 409 | 复核业务编号对应的原参数及资源状态 |
| 429 | 按 Retry-After 等待后重试 |
| 503 | 检查支付签名、计费或供应商服务配置 |

收到超时或连接中断时，充值和划拨复用原业务单号查询或重试。模型推理沿用对应协议的重试语义。异步任务记录任务编号后查询结果。订单到账与用量入账以服务端账单、流水和事件为准。
