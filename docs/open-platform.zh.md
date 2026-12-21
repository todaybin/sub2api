# Sub2API 开放平台接入

## 注册、开通应用与获取模型

1. 开发者在 Sub2API 注册并登录。需要 API 接入注册时使用 `POST /api/v1/auth/register`，发送 `email`、`password`，按站点要求补充验证码或邀请参数。登录使用 `POST /api/v1/auth/login`。
2. 用用户登录凭据调用 `GET /api/v1/user/open-platform/applications` 查看自己的应用，或 `POST` 同一路径申请。提交 `name`、`purpose` 和固定的钱包模式 `shared` 或 `merchant`。管理员审批后开通，也可直接创建应用。
3. 使用用户登录凭据，通过 `GET/POST /api/v1/user/open-platform/applications/{app_id}/keys` 查询和签发应用密钥。签发提交 `name` 和 `scopes`，例如 `{"name":"商店服务端","scopes":["app:read","recharge","inference","usage:read"]}`。明文只显示一次。通过 `DELETE /api/v1/user/open-platform/applications/{app_id}/keys/{key_id}` 吊销。
4. 应用密钥带 `app:read` 时可查询 `GET /api/v1/open-platform/inference-group`，返回绑定分组的 `id`、`name` 和 `platform`。尚未配置时 `data` 为 `null`。使用 `inference` 权限调用 `GET /v1/models`。子商户模式按模型请求规则提供已启用的子商户标识。个人 API Key 的 `GET /api/v1/groups/available` 使用用户登录凭据，用于查询个人分组。
5. 套餐维护、应用审批、分组绑定和退款使用管理员权限。第三方服务端持有应用密钥，浏览器付款使用订单收银台票据。

<h2 id="payment">充值与支付接入</h2>

应用详情的「支付信息」显示当前在售套餐、可用渠道及调用示例。部署单独的 VitePress 文档站时，可在 Sub2API 前端构建配置中设置 `VITE_DEVELOPER_DOCS_URL` 指向对应的开放平台文档页。第三方服务端调用应用接口时发送 `Authorization: Bearer <应用密钥>`，充值接口要求 `recharge` 权限。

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

将响应中的 `data.checkout_url` 按本站基地址解析后发给付款人。付款人无需注册或登录 Sub2API。使用自己的扫码页面时，可从本单 `checkout_url` 提取 `ticket` 并查询订单支付信息。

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

## 两种计费方式

- `shared` 总账号扣费。所有调用从应用总钱包扣积分。每次调用可以附带自定义 `external_user_id`，用于查询第三方不同用户的用量。该标识对应的用户无需在本站注册。
- `merchant` 子商户积分。用户通过应用归属用户的现有邀请链接注册，成为他的直推。应用从直推用户中绑定子商户，再从总钱包划拨积分。模型调用从已绑定子商户的钱包扣积分。

计费模式在创建应用时确定。需要同时使用两种方式时创建两个应用。应用钱包、子商户钱包、个人积分钱包分别记账。充值到应用总钱包后，可分配给当前应用已绑定的子商户。收回金额受未冻结可用积分限制。

## 地址、鉴权与响应

以当前站点为 `BASE_URL`。第三方管理接口前缀为 `/api/v1/open-platform`，使用 `Authorization: Bearer <APP_KEY>`。

管理接口成功响应为 `{"code":0,"message":"success","data":...}`。积分和金额字段使用十进制字符串。积分最多 8 位小数。模型接口遵循对应供应商协议。

业务编号使用 1 至 128 个英文字母、数字或 `_.:-`。充值传 `merchant_order_no`，划拨传 `merchant_transfer_no`，均在当前应用内唯一。重试复用业务编号和全部原参数。相同请求重放返回原结果，参数变化返回 HTTP 409。

管理列表最多返回 100 条。倒序列表传本页末项编号作为 `before`，直推候选传末项 `user_id` 为 `after`，套餐传 `offset`。用量的 `from` 为包含边界，`to` 为排除边界，使用 RFC3339 时间。

## 总账号调用与原始用户标识

例如第三方服务端向 Chat Completions 发起请求时携带以下请求头。

```http
Authorization: Bearer <APP_KEY>
X-External-User-Id: %20%E5%AE%A2%E6%88%B7%2B%2520%20
X-External-User-Id-Encoding: percent-utf8
Content-Type: application/json
```

原始标识为 ` 客户+%20 `，包括首尾空格。使用 JavaScript `encodeURIComponent(originalUserId)` 进行 UTF-8 百分号编码。服务端只解码一次，保留大小写、Unicode 字符和空格。最多 128 个 Unicode 字符，拒绝控制字符。缺省编码头时，标识按原字符串读取。

JSON 请求中的 `external_user_id` 直接传原始字符串。查询参数使用标准 URL 编码。账单和事件返回原始字符串。子商户模式的调用头须匹配当前应用内已启用的绑定标识。

```bash
curl "$BASE_URL/v1/chat/completions" \
  -H "Authorization: Bearer $APP_KEY" \
  -H "X-External-User-Id: %E5%AE%A2%E6%88%B7-001" \
  -H "X-External-User-Id-Encoding: percent-utf8" \
  -H "Content-Type: application/json" \
  -d '{"model":"后台分组内模型","messages":[{"role":"user","content":"你好"}]}'
```

## 第三方管理接口

下表均位于 `/api/v1/open-platform`。

| 方法与路径 | 权限 | 请求或结果 |
| --- | --- | --- |
| GET /app | app:read | 当前应用 |
| GET /inference-group | app:read | 当前应用已绑定的模型分组 |
| GET /wallet | app:read | balance、reserved、available |
| GET /wallet/ledger | app:read | 总钱包流水，before |
| GET /payment-methods | recharge | payment_method、currency |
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
| GET /usage | usage:read | before、external_user_id、model、from、to |
| GET /usage/{usage_id} | usage:read | 单条用量 |
| GET /usage/summary | usage:read | requests、input_tokens、output_tokens、points |
| GET /events | usage:read | after，返回 items、next_cursor、has_more |
| GET /billing-webhook | webhook:manage | 回调配置 |
| PUT /billing-webhook | webhook:manage | url、enabled |
| GET /billing-webhook/deliveries | webhook:manage | 投递状态与次数，before |

划拨示例为 `{"merchant_transfer_no":"allocate-001","points":"100"}`。分配和收回共用划拨编号空间。目标只能是路径中指定的当前应用子商户。

单条用量包括 `usage_id`、`external_user_id`、`request_id`、`model`、Token 数、`media_type`、`image_count`、`metadata`、实扣 `points`、`settled_at`。语音元数据可包含实际秒数、计费秒数和起计秒数。视频元数据包含任务编号及供应商计量。

## 模型接口

模型请求使用拥有 `inference` 权限的应用密钥。分组决定可用模型、路由和价格。价格与起计时长由后台维护，语音按现有语音服务价格版本计量。

| 能力 | 方法与路径 |
| --- | --- |
| 模型目录 | GET /v1/models、/v1/models/{model} |
| 文本与向量 | POST /v1/chat/completions、/v1/responses、/v1/responses/{subpath}、/v1/messages、/v1/messages/count_tokens、/v1/embeddings、/v1/systemone |
| 搜索 | POST /v1/alpha/search、/v1/web_search、/v1/x_search |
| 同步图片 | POST /v1/images/generations、/v1/images/edits |
| 异步图片 | POST /v1/images/generations/async、/v1/images/edits/async，GET /v1/images/tasks/{task_id} |
| 批量图片 | /v1/images/batches 下已注册的创建、列表、详情、取消和下载接口 |
| Gemini 原生 | GET /v1beta/models、/v1beta/models/{model}，POST /v1beta/models/{model}:{action} |
| Gemini 显式缓存 | GET/POST /v1beta/cachedContents，GET/PATCH/DELETE /v1beta/cachedContents/{cache_id} |
| Responses WebSocket | GET /v1/responses、/responses、/backend-api/codex/responses，使用 WebSocket Upgrade |
| Grok 视频 | POST /v1/videos、/v1/videos/generations、/v1/videos/edits、/v1/videos/extensions，GET 对应路径下的 /{request_id} 和 /{request_id}/content |
| Seedance 视频 | POST /api/v3/contents/generations/tasks，GET/DELETE /api/v3/contents/generations/tasks/{task_id} |
| WebRTC 实时通话 | POST /v1/live 或 /backend-api/codex/realtime/calls，GET 创建响应 Location 指向的旁路 WebSocket |
| 语音目录与会话 | GET /v1/speech/catalog，POST /v1/speech/sessions，GET /v1/speech/sessions/{id}/usage |
| 语音执行 | 使用会话创建响应中的票据和执行地址，支持实时识别、一句话识别、语音合成及实时语音能力 |

文本、搜索、图片兼容已注册的无 `/v1` 前缀别名。Antigravity 和 Codex Responses 别名遵循同样的应用鉴权。异步和批量图片沿用任务归属，查询任务须使用相同调用标识。

视频的 Grok 接口支持无 `/v1` 前缀别名。Seedance 的路径前缀也可以使用 `/v3`、`/v1` 或省略。异步视频先冻结积分，结果确认后结算。读取任务、续接 Responses 或访问 Gemini 缓存时应传回创建时的原始调用标识。

WebRTC 实时通话需要在应用模型分组启用 Live。创建请求接受 SDP 和会话对象，返回 SDP 和 `Location`。系统按会话上限先冻结积分，再按确认的存活时长结算。价格使用与请求模型同名、且对分组开放的实时合成服务分钟价和最低计费秒数，缺省为 1000 积分/分钟、6 秒起计。

## 接收事件与账单推送

使用 `PUT /billing-webhook` 保存 `{"url":"https://第三方域名/billing","enabled":true}`。首次启用或修改配置时保存响应中的 `secret`。后续查询仅返回地址及启用状态。更新配置会轮换签名密钥并取消旧配置下等待投递的任务。

每个事件包括 `event_id`、`event_type`、`app_id`、`created_at`、`data`。类型包括 `usage.settled`、`recharge.credited`、`recharge.refunded`。

签名头为 `X-Webhook-Timestamp` 和 `X-Webhook-Signature`。签名内容为时间戳字符串加 `.` 再加原始请求正文，使用回调密钥计算 HMAC-SHA256，输出十六进制。验签须使用原始字节，并检查时间戳时效，使用标准库的恒定时间比较函数。重试时事件编号保持一致，投递时间戳和签名重新生成。

第三方保存业务处理结果后返回 HTTP 200，正文精确为 `success`。包含换行或额外 JSON 的响应会继续重试。第三方按 `event_id` 去重，重复事件确认已处理后同样返回 `success`。

首次立即入队投递。每次失败后按 1、5、10、20、30、60、120、240 分钟继续等待，此后每次间隔翻倍。总共最多投递 20 次，包含首次。后台持久化次数、下次投递时间和租约。第 20 次仍未确认后状态为 `exhausted`。

使用 `GET /events?after=0` 拉取事件，持久化 `next_cursor` 后继续请求，直到 `has_more=false`。主动推送与拉取共享事件编号，可用于补账。

## 用户中心和管理员接口

用户中心接口前缀为 `/api/v1/user/open-platform`，使用平台用户登录会话。

- GET/POST /applications，列表和提交申请。
- /applications/{app_id} 下提供上面的应用管理接口。
- GET /applications/{app_id}/eligible-users 获取可绑定的直推用户。
- GET/POST /applications/{app_id}/keys，DELETE /applications/{app_id}/keys/{key_id} 管理应用密钥。

管理员前缀为 `/api/v1/admin/open-platform`，使用管理员登录会话及对应后台权限。管理员拥有上述应用管理入口，并可使用以下接口。

- POST /applications 直接创建，填写 owner_id、name、purpose、mode。
- PATCH /applications/{app_id} 审批、停用或启用，填写 status、reason。
- GET /applications/{app_id}/inference-groups 查询可用模型分组。
- PUT /applications/{app_id}/inference-group 保存 group_id。
- GET/POST /recharge-packages，GET/PATCH /recharge-packages/{package_id} 管理套装包。字段为 name、price、currency、points、sort_order、enabled。
- GET /recharge-orders 查询所有应用充值订单。
- POST /recharge-orders/{order_id}/verify、/retry、/refund、/refund/query 完成查单、重试入账、整单退款及退款确认。

管理员通过 `GET /applications/{app_id}/video-tasks` 查询视频冻结与提交状态。供应商结果未知时，核对后调用 `POST /applications/{app_id}/video-tasks/{reservation_id}/resolve`，传 `reason`，并选择传真实 `task_id` 或 `failure_confirmed: true`。确认任务存在后进入查询与结算流程，确认任务未创建后释放冻结。

公开收银台接口为 `POST /api/v1/open-platform/public/checkout/resolve`，填写 `ticket` 和可选 `verify`。该入口凭订单票据访问。

微信内打开收银台时，返回中的 `oauth_url` 用于进入付款授权。授权完成后使用原订单票据和 `wechat_resume_token` 继续请求收银台。桌面浏览器可展示支付二维码。平台托管收银台会自动处理这些步骤，第三方直接打开创建订单返回的 `checkout_url` 即可。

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

### 区分总账户与子商户用量

- 总账户模式可按 `GET /usage?wallet_type=application&external_user_id=客户-001` 查询。客户端对查询参数执行 URL 编码。终端用户只传自己的业务标识，无需注册。
- 子商户模式通过 `GET /users` 取得子商户 ID，通过 `PATCH /users/{merchant_id}` 提交 `{"enabled":false}` 停用或提交 `true` 启用。使用 `GET /users/{merchant_id}/wallet` 查可用积分。
- 子商户扣费明细用 `GET /usage?wallet_type=merchant&merchant_id=25`，汇总用 `GET /usage/summary` 加相同筛选参数。可叠加 `external_user_id`、`model`、`from`、`to`。停用后历史记录可查。
- 划拨和收回使用 `POST /users/{merchant_id}/allocate` 或 `/reclaim`，传 `{"merchant_transfer_no":"transfer-001","points":"100"}`。服务端只在当前应用总钱包和当前应用的已绑定直推子商户之间变更余额。可用积分不足时返回 `INSUFFICIENT_POINTS`，整笔失败。

### 消费分销返利

已结算模型消费按实扣资产计算一级直推返利，余额返余额，积分返积分。普通密钥按账号归属，总账户模式按应用归属用户，子商户模式按实际扣费的子商户。充值返利同时沿用。返利解冻后由邀请人在个人分销页面领取。积分返利也可由登录用户调用 `POST /api/v1/user/aff/points/claim` 领取。第三方消费账单仍记录原扣费。积分返利上限在后台「设置 → 分销」单独配置，填 0 表示不限额。
