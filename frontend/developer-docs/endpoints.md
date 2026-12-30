# 完整接口清单

查询开放平台业务接口的参数与响应结构时，可<a href="/developer-docs/open-platform.openapi.json" download>下载 OpenAPI JSON</a>。模型推理接口的请求体和响应体使用相应的模型协议，按[模型调用指南](./inference.md)和应用模型目录选择。

## 应用管理 {#application}

使用带相应权限的应用密钥。所有资源限定在当前应用内。

| 方法 | 路径 | 权限或凭据 | 用途 |
| --- | --- | --- | --- |
| GET | `/api/v1/open-platform/app` | `app:read` | 当前应用 |
| GET | `/api/v1/open-platform/wallet` | `app:read` | 总钱包 |
| GET | `/api/v1/open-platform/wallet/ledger` | `app:read` | 总钱包流水 |
| GET | `/api/v1/open-platform/account-groups` | `merchants:manage` | 查询当前应用可用于账号密钥的专属积分分组 |
| GET | `/api/v1/open-platform/accounts` | `merchants:manage` | 列出本应用第三方专用账号 |
| POST | `/api/v1/open-platform/accounts` | `merchants:manage` | 开户并可选签发模型密钥 |
| GET | `/api/v1/open-platform/accounts/{merchant_id}` | `merchants:manage` | 查询账号 |
| PATCH | `/api/v1/open-platform/accounts/{merchant_id}` | `merchants:manage` | 启用或停用账号 |
| GET | `/api/v1/open-platform/accounts/{merchant_id}/wallet` | `merchants:manage` | 查询账号钱包 |
| GET | `/api/v1/open-platform/accounts/{merchant_id}/ledger` | `merchants:manage` | 查询账号钱包流水 |
| POST | `/api/v1/open-platform/accounts/{merchant_id}/allocate` | `points:transfer` | 从本应用总钱包划拨积分 |
| POST | `/api/v1/open-platform/accounts/{merchant_id}/reclaim` | `points:transfer` | 从账号收回可用积分 |
| GET | `/api/v1/open-platform/accounts/{merchant_id}/keys` | `merchants:manage` | 列出账号密钥 |
| POST | `/api/v1/open-platform/accounts/{merchant_id}/keys` | `merchants:manage` | 签发账号模型密钥 |
| PUT | `/api/v1/open-platform/accounts/{merchant_id}/keys/{key_id}/group` | `merchants:manage` | 更新账号密钥分组 |
| DELETE | `/api/v1/open-platform/accounts/{merchant_id}/keys/{key_id}` | `merchants:manage` | 吊销账号密钥 |
| GET | `/api/v1/open-platform/users` | `merchants:manage` | 子商户列表 |
| POST | `/api/v1/open-platform/users` | `merchants:manage` | 绑定直推用户 |
| GET | `/api/v1/open-platform/users/{merchant_id}` | `merchants:manage` | 子商户详情 |
| PATCH | `/api/v1/open-platform/users/{merchant_id}` | `merchants:manage` | 启用或停用子商户 |
| GET | `/api/v1/open-platform/users/{merchant_id}/wallet` | `merchants:manage` | 子商户钱包 |
| GET | `/api/v1/open-platform/users/{merchant_id}/ledger` | `merchants:manage` | 子商户流水 |
| POST | `/api/v1/open-platform/users/{merchant_id}/allocate` | `points:transfer` | 总钱包划拨给本应用子商户 |
| POST | `/api/v1/open-platform/users/{merchant_id}/reclaim` | `points:transfer` | 本应用子商户收回到总钱包 |
| GET | `/api/v1/open-platform/payment-methods` | `recharge` | 支持开放平台收银台的人民币支付方式 |
| GET | `/api/v1/open-platform/recharge-packages` | `recharge` | 在售充值套餐 |
| GET | `/api/v1/open-platform/recharge-orders` | `recharge` | 充值订单列表 |
| POST | `/api/v1/open-platform/recharge-orders` | `recharge` | 创建免登录充值订单 |
| GET | `/api/v1/open-platform/recharge-orders/{order_id}` | `recharge` | 充值订单详情 |
| POST | `/api/v1/open-platform/recharge-orders/{order_id}/verify` | `recharge` | 向渠道查询支付结果 |
| GET | `/api/v1/open-platform/usage` | `usage:read` | 用量明细 |
| GET | `/api/v1/open-platform/usage/summary` | `usage:read` | 用量汇总 |
| GET | `/api/v1/open-platform/usage/{usage_id}` | `usage:read` | 用量详情 |
| GET | `/api/v1/open-platform/events` | `usage:read` | 增量事件 |
| GET | `/api/v1/open-platform/billing-webhook` | `webhook:manage` | 账单推送配置 |
| PUT | `/api/v1/open-platform/billing-webhook` | `webhook:manage` | 保存账单推送配置 |
| GET | `/api/v1/open-platform/billing-webhook/deliveries` | `webhook:manage` | 账单投递结果 |
| GET | `/api/v1/open-platform/inference-group` | `app:read` | 获取当前应用已绑定的模型分组 |

## 模型推理 {#inference}

使用带 `inference` 权限的应用密钥，或[第三方专用账号模型密钥](./accounts.md)。实际可用模型和协议取决于应用绑定的分组。重查任务时沿用提交任务时的调用标识。

| 方法 | 路径 | 权限或凭据 | 用途 |
| --- | --- | --- | --- |
| GET | `/v1/responses` | `inference` | 建立 Responses WebSocket 连接 |
| POST | `/v1/responses` | `inference` | 生成 Responses 响应，支持流式输出 |
| GET | `/responses` | `inference` | 建立 Responses WebSocket 连接（兼容路径） |
| POST | `/responses` | `inference` | 生成 Responses 响应，支持流式输出（兼容路径） |
| GET | `/backend-api/codex/responses` | `inference` | 建立 Responses WebSocket 连接（兼容路径） |
| POST | `/backend-api/codex/responses` | `inference` | 生成 Responses 响应，支持流式输出（兼容路径） |
| POST | `/v1/live` | `inference` | 创建实时会话 |
| GET | `/v1/live/{call_id}` | `inference` | 连接实时会话的 Sideband WebSocket |
| POST | `/backend-api/codex/realtime/calls` | `inference` | 创建实时会话（兼容路径） |
| GET | `/backend-api/codex/{call_id}` | `inference` | 连接实时会话的 Sideband WebSocket（兼容路径） |
| GET | `/v1beta/cachedContents` | `inference` | 列出上下文缓存 |
| POST | `/v1beta/cachedContents` | `inference` | 创建上下文缓存 |
| GET | `/v1beta/cachedContents/{cache_id}` | `inference` | 查询上下文缓存 |
| PATCH | `/v1beta/cachedContents/{cache_id}` | `inference` | 更新上下文缓存 |
| DELETE | `/v1beta/cachedContents/{cache_id}` | `inference` | 删除上下文缓存 |
| POST | `/v1/videos` | `inference` | 提交视频生成任务 |
| GET | `/v1/videos/{request_id}` | `inference` | 查询视频任务状态 |
| GET | `/v1/videos/{request_id}/content` | `inference` | 下载成品视频 |
| POST | `/v1/videos/generations` | `inference` | 提交视频生成任务 |
| GET | `/v1/videos/generations/{request_id}` | `inference` | 查询视频任务状态 |
| GET | `/v1/videos/generations/{request_id}/content` | `inference` | 下载成品视频 |
| POST | `/v1/videos/edits` | `inference` | 提交视频编辑任务 |
| GET | `/v1/videos/edits/{request_id}` | `inference` | 查询视频任务状态 |
| GET | `/v1/videos/edits/{request_id}/content` | `inference` | 下载成品视频 |
| POST | `/v1/videos/extensions` | `inference` | 提交视频续写任务 |
| GET | `/v1/videos/extensions/{request_id}` | `inference` | 查询视频任务状态 |
| GET | `/v1/videos/extensions/{request_id}/content` | `inference` | 下载成品视频 |
| POST | `/videos` | `inference` | 提交视频生成任务（兼容路径） |
| GET | `/videos/{request_id}` | `inference` | 查询视频任务状态（兼容路径） |
| GET | `/videos/{request_id}/content` | `inference` | 下载成品视频（兼容路径） |
| POST | `/videos/generations` | `inference` | 提交视频生成任务（兼容路径） |
| GET | `/videos/generations/{request_id}` | `inference` | 查询视频任务状态（兼容路径） |
| GET | `/videos/generations/{request_id}/content` | `inference` | 下载成品视频（兼容路径） |
| POST | `/videos/edits` | `inference` | 提交视频编辑任务（兼容路径） |
| GET | `/videos/edits/{request_id}` | `inference` | 查询视频任务状态（兼容路径） |
| GET | `/videos/edits/{request_id}/content` | `inference` | 下载成品视频（兼容路径） |
| POST | `/videos/extensions` | `inference` | 提交视频续写任务（兼容路径） |
| GET | `/videos/extensions/{request_id}` | `inference` | 查询视频任务状态（兼容路径） |
| GET | `/videos/extensions/{request_id}/content` | `inference` | 下载成品视频（兼容路径） |
| POST | `/api/v3/contents/generations/tasks` | `inference` | 提交 Seedance 视频任务 |
| GET | `/api/v3/contents/generations/tasks/{task_id}` | `inference` | 查询 Seedance 视频任务 |
| DELETE | `/api/v3/contents/generations/tasks/{task_id}` | `inference` | 删除 Seedance 视频任务 |
| POST | `/v3/contents/generations/tasks` | `inference` | 提交 Seedance 视频任务（兼容路径） |
| GET | `/v3/contents/generations/tasks/{task_id}` | `inference` | 查询 Seedance 视频任务（兼容路径） |
| DELETE | `/v3/contents/generations/tasks/{task_id}` | `inference` | 删除 Seedance 视频任务（兼容路径） |
| POST | `/v1/contents/generations/tasks` | `inference` | 提交 Seedance 视频任务（兼容路径） |
| GET | `/v1/contents/generations/tasks/{task_id}` | `inference` | 查询 Seedance 视频任务（兼容路径） |
| DELETE | `/v1/contents/generations/tasks/{task_id}` | `inference` | 删除 Seedance 视频任务（兼容路径） |
| POST | `/contents/generations/tasks` | `inference` | 提交 Seedance 视频任务（兼容路径） |
| GET | `/contents/generations/tasks/{task_id}` | `inference` | 查询 Seedance 视频任务（兼容路径） |
| DELETE | `/contents/generations/tasks/{task_id}` | `inference` | 删除 Seedance 视频任务（兼容路径） |
| GET | `/v1/models` | `inference` | 列出应用可见模型 |
| GET | `/v1/models/{model}` | `inference` | 查询指定模型 |
| POST | `/v1/chat/completions` | `inference` | 生成 Chat Completions 对话响应 |
| POST | `/v1/responses/{subpath}` | `inference` | 调用 Responses 子接口，如 input_tokens |
| POST | `/v1/messages` | `inference` | 生成 Messages 对话响应 |
| POST | `/v1/messages/count_tokens` | `inference` | 统计 Messages 输入 Token 数 |
| POST | `/v1/embeddings` | `inference` | 获取文本向量 |
| POST | `/v1/systemone` | `inference` | 调用 System One 推理 |
| POST | `/v1/alpha/search` | `inference` | 使用 Alpha Search 检索 |
| POST | `/v1/web_search` | `inference` | 搜索网页 |
| POST | `/v1/x_search` | `inference` | 搜索 X 内容 |
| POST | `/v1/images/generations` | `inference` | 同步生成图片 |
| POST | `/v1/images/edits` | `inference` | 同步编辑图片 |
| POST | `/v1/images/generations/async` | `inference` | 提交异步图片生成任务 |
| POST | `/v1/images/edits/async` | `inference` | 提交异步图片编辑任务 |
| GET | `/v1/images/tasks/{task_id}` | `inference` | 查询异步图片任务与结果 |
| POST | `/v1/images/batches` | `inference` | 提交图片批处理 |
| GET | `/v1/images/batches` | `inference` | 列出图片批处理任务 |
| GET | `/v1/images/batches/models` | `inference` | 列出支持图片批处理的模型 |
| GET | `/v1/images/batches/{id}` | `inference` | 查询图片批处理任务 |
| DELETE | `/v1/images/batches/{id}` | `inference` | 删除图片批处理任务 |
| GET | `/v1/images/batches/{id}/items` | `inference` | 列出图片批处理任务子项 |
| GET | `/v1/images/batches/{id}/items/{custom_id}/content` | `inference` | 下载指定批处理子项内容 |
| GET | `/v1/images/batches/{id}/download` | `inference` | 下载图片批处理结果 |
| POST | `/v1/images/batches/{id}/cancel` | `inference` | 取消图片批处理任务 |
| DELETE | `/v1/images/batches/{id}/outputs` | `inference` | 删除图片批处理输出 |
| GET | `/v1beta/models` | `inference` | 列出 Gemini 协议下的模型 |
| GET | `/v1beta/models/{model}` | `inference` | 查询 Gemini 模型详情 |
| POST | `/v1beta/models/{model}:{action}` | `inference` | 执行 Gemini 模型操作，如 generateContent |
| GET | `/v1/speech/catalog` | `inference` | 查询语音能力和可用模型 |
| POST | `/v1/speech/sessions` | `inference` | 创建语音会话并取得执行票据 |
| GET | `/v1/speech/sessions/{id}/usage` | `inference` | 查询语音会话的时长与结算结果 |
| GET | `/models` | `inference` | 列出应用可见模型（兼容路径） |
| GET | `/models/{model}` | `inference` | 查询指定模型（兼容路径） |
| POST | `/chat/completions` | `inference` | 生成 Chat Completions 对话响应（兼容路径） |
| POST | `/responses/{subpath}` | `inference` | 调用 Responses 子接口，如 input_tokens（兼容路径） |
| POST | `/embeddings` | `inference` | 获取文本向量（兼容路径） |
| POST | `/messages/count_tokens` | `inference` | 统计 Messages 输入 Token 数（兼容路径） |
| POST | `/alpha/search` | `inference` | 使用 Alpha Search 检索（兼容路径） |
| POST | `/web_search` | `inference` | 搜索网页（兼容路径） |
| POST | `/x_search` | `inference` | 搜索 X 内容（兼容路径） |
| POST | `/images/generations` | `inference` | 同步生成图片（兼容路径） |
| POST | `/images/edits` | `inference` | 同步编辑图片（兼容路径） |
| POST | `/images/generations/async` | `inference` | 提交异步图片生成任务（兼容路径） |
| POST | `/images/edits/async` | `inference` | 提交异步图片编辑任务（兼容路径） |
| GET | `/images/tasks/{task_id}` | `inference` | 查询异步图片任务与结果（兼容路径） |
| GET | `/backend-api/codex/models` | `inference` | 列出 Codex 兼容客户端可见模型（兼容路径） |
| POST | `/backend-api/codex/responses/{subpath}` | `inference` | 调用 Responses 子接口，如 input_tokens（兼容路径） |
| POST | `/backend-api/codex/alpha/search` | `inference` | 使用 Alpha Search 检索（兼容路径） |
| GET | `/antigravity/models` | `inference` | 列出 Antigravity 分组可用模型（兼容路径） |
| GET | `/antigravity/v1/models` | `inference` | 列出应用可见模型（兼容路径） |
| POST | `/antigravity/v1/messages` | `inference` | 生成 Messages 对话响应（兼容路径） |
| POST | `/antigravity/v1/messages/count_tokens` | `inference` | 统计 Messages 输入 Token 数（兼容路径） |
| GET | `/antigravity/v1beta/models` | `inference` | 列出 Gemini 协议下的模型（兼容路径） |
| GET | `/antigravity/v1beta/models/{model}` | `inference` | 查询 Gemini 模型详情（兼容路径） |
| POST | `/antigravity/v1beta/models/{model}:{action}` | `inference` | 执行 Gemini 模型操作，如 generateContent（兼容路径） |

## 语音执行 {#speech-execution}

创建会话后，在 60 秒内使用返回的 `executionPath` 与 `Authorization: Bearer <ticket>`。实时接口需要 WebSocket 握手，票据仅可兑换一次。

| 方法 | 路径 | 权限或凭据 | 用途 |
| --- | --- | --- | --- |
| GET | `/v1/speech/sessions/{id}/stream` | 语音票据 | 实时语音识别 WebSocket |
| POST | `/v1/speech/sessions/{id}/transcription` | 语音票据 | 单句语音识别 |
| POST | `/v1/speech/sessions/{id}/synthesis` | 语音票据 | 单句语音合成 |
| GET | `/v1/speech/sessions/{id}/synthesis-stream` | 语音票据 | 实时语音合成 WebSocket |

## 注册、登录与个人密钥 {#developer-account}

新用户通过 ZoomTK 平台开通，已有账号可继续登录。登录后使用用户令牌查询个人分组和维护个人 API Key。

| 方法 | 路径 | 权限或凭据 | 用途 |
| --- | --- | --- | --- |
| POST | `/api/v1/auth/login` | 按请求提供 | 账号密码登录 |
| POST | `/api/v1/auth/login/2fa` | 按请求提供 | 提交登录二次验证 |
| POST | `/api/v1/auth/refresh` | 按请求提供 | 刷新登录凭据 |
| POST | `/api/v1/auth/logout` | 按请求提供 | 注销登录凭据 |
| GET | `/api/v1/auth/me` | 用户登录令牌 | 查询当前登录用户 |
| GET | `/api/v1/keys` | 用户登录令牌 | 列出个人 API Key |
| POST | `/api/v1/keys` | 用户登录令牌 | 创建个人 API Key |
| GET | `/api/v1/keys/{id}` | 用户登录令牌 | 查询个人 API Key |
| PUT | `/api/v1/keys/{id}` | 用户登录令牌 | 修改个人 API Key |
| DELETE | `/api/v1/keys/{id}` | 用户登录令牌 | 删除个人 API Key |
| GET | `/api/v1/groups/available` | 用户登录令牌 | 查询个人可用分组 |
| GET | `/api/v1/groups/rates` | 用户登录令牌 | 查询个人分组倍率 |
| POST | `/api/v1/user/aff/points/claim` | 用户登录令牌 | 领取已解冻的个人积分返利 |

## 应用所有者 {#application-owner}

使用用户登录令牌管理自己名下的应用，包含创建应用、签发密钥和查询直推候选。上文第三方专用账号接口也可使用用户登录令牌，通过 `/api/v1/user/open-platform/applications/{app_id}` 下的同名路径调用。

| 方法 | 路径 | 权限或凭据 | 用途 |
| --- | --- | --- | --- |
| GET | `/api/v1/user/open-platform/applications/{app_id}/app` | 应用归属用户登录令牌 | 当前应用 |
| GET | `/api/v1/user/open-platform/applications/{app_id}/wallet` | 应用归属用户登录令牌 | 总钱包 |
| GET | `/api/v1/user/open-platform/applications/{app_id}/wallet/ledger` | 应用归属用户登录令牌 | 总钱包流水 |
| GET | `/api/v1/user/open-platform/applications/{app_id}/users` | 应用归属用户登录令牌 | 子商户列表 |
| POST | `/api/v1/user/open-platform/applications/{app_id}/users` | 应用归属用户登录令牌 | 绑定直推用户 |
| GET | `/api/v1/user/open-platform/applications/{app_id}/users/{merchant_id}` | 应用归属用户登录令牌 | 子商户详情 |
| PATCH | `/api/v1/user/open-platform/applications/{app_id}/users/{merchant_id}` | 应用归属用户登录令牌 | 启用或停用子商户 |
| GET | `/api/v1/user/open-platform/applications/{app_id}/users/{merchant_id}/wallet` | 应用归属用户登录令牌 | 子商户钱包 |
| GET | `/api/v1/user/open-platform/applications/{app_id}/users/{merchant_id}/ledger` | 应用归属用户登录令牌 | 子商户流水 |
| POST | `/api/v1/user/open-platform/applications/{app_id}/users/{merchant_id}/allocate` | 应用归属用户登录令牌 | 总钱包划拨给本应用子商户 |
| POST | `/api/v1/user/open-platform/applications/{app_id}/users/{merchant_id}/reclaim` | 应用归属用户登录令牌 | 本应用子商户收回到总钱包 |
| GET | `/api/v1/user/open-platform/applications/{app_id}/payment-methods` | 应用归属用户登录令牌 | 支持开放平台收银台的人民币支付方式 |
| GET | `/api/v1/user/open-platform/applications/{app_id}/recharge-packages` | 应用归属用户登录令牌 | 在售充值套餐 |
| GET | `/api/v1/user/open-platform/applications/{app_id}/recharge-orders` | 应用归属用户登录令牌 | 充值订单列表 |
| POST | `/api/v1/user/open-platform/applications/{app_id}/recharge-orders` | 应用归属用户登录令牌 | 创建免登录充值订单（仅接口下单模式开启时禁用） |
| GET | `/api/v1/user/open-platform/applications/{app_id}/recharge-orders/{order_id}` | 应用归属用户登录令牌 | 充值订单详情 |
| POST | `/api/v1/user/open-platform/applications/{app_id}/recharge-orders/{order_id}/verify` | 应用归属用户登录令牌 | 向渠道查询支付结果 |
| GET | `/api/v1/user/open-platform/applications/{app_id}/usage` | 应用归属用户登录令牌 | 用量明细 |
| GET | `/api/v1/user/open-platform/applications/{app_id}/usage/summary` | 应用归属用户登录令牌 | 用量汇总 |
| GET | `/api/v1/user/open-platform/applications/{app_id}/usage/{usage_id}` | 应用归属用户登录令牌 | 用量详情 |
| GET | `/api/v1/user/open-platform/applications/{app_id}/events` | 应用归属用户登录令牌 | 增量事件 |
| GET | `/api/v1/user/open-platform/applications/{app_id}/billing-webhook` | 应用归属用户登录令牌 | 账单推送配置 |
| PUT | `/api/v1/user/open-platform/applications/{app_id}/billing-webhook` | 应用归属用户登录令牌 | 保存账单推送配置 |
| GET | `/api/v1/user/open-platform/applications/{app_id}/billing-webhook/deliveries` | 应用归属用户登录令牌 | 账单投递结果 |
| GET | `/api/v1/user/open-platform/applications/{app_id}/eligible-users` | 应用归属用户登录令牌 | 可绑定直推用户 |
| GET | `/api/v1/user/open-platform/applications/{app_id}/keys` | 应用归属用户登录令牌 | 应用密钥列表 |
| POST | `/api/v1/user/open-platform/applications/{app_id}/keys` | 应用归属用户登录令牌 | 签发应用密钥 |
| DELETE | `/api/v1/user/open-platform/applications/{app_id}/keys/{key_id}` | 应用归属用户登录令牌 | 吊销应用密钥 |
| GET | `/api/v1/user/open-platform/applications` | 应用归属用户登录令牌 | 应用列表 |
| POST | `/api/v1/user/open-platform/applications` | 应用归属用户登录令牌 | 创建并开通应用 |
| GET | `/api/v1/user/open-platform/applications/{app_id}/inference-group` | 应用归属用户登录令牌 | 获取当前应用已绑定的模型分组 |

## 免登录收银台 {#checkout}

使用该笔订单的 ticket 查询付款信息。

| 方法 | 路径 | 权限或凭据 | 用途 |
| --- | --- | --- | --- |
| POST | `/api/v1/open-platform/public/checkout/resolve` | 订单票据 | 凭订单票据读取收银台 |

## 管理员 {#administrator}

使用管理员登录令牌。以下操作包括历史申请处理、分组绑定、套餐管理、入账重试和退款。

| 方法 | 路径 | 权限或凭据 | 用途 |
| --- | --- | --- | --- |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/app` | 管理员登录令牌 | 当前应用 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/wallet` | 管理员登录令牌 | 总钱包 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/wallet/ledger` | 管理员登录令牌 | 总钱包流水 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/users` | 管理员登录令牌 | 子商户列表 |
| POST | `/api/v1/admin/open-platform/applications/{app_id}/users` | 管理员登录令牌 | 绑定直推用户 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/users/{merchant_id}` | 管理员登录令牌 | 子商户详情 |
| PATCH | `/api/v1/admin/open-platform/applications/{app_id}/users/{merchant_id}` | 管理员登录令牌 | 启用或停用子商户 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/users/{merchant_id}/wallet` | 管理员登录令牌 | 子商户钱包 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/users/{merchant_id}/ledger` | 管理员登录令牌 | 子商户流水 |
| POST | `/api/v1/admin/open-platform/applications/{app_id}/users/{merchant_id}/allocate` | 管理员登录令牌 | 总钱包划拨给本应用子商户 |
| POST | `/api/v1/admin/open-platform/applications/{app_id}/users/{merchant_id}/reclaim` | 管理员登录令牌 | 本应用子商户收回到总钱包 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/payment-methods` | 管理员登录令牌 | 支持开放平台收银台的人民币支付方式 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/recharge-packages` | 管理员登录令牌 | 在售充值套餐 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/recharge-orders` | 管理员登录令牌 | 充值订单列表 |
| POST | `/api/v1/admin/open-platform/applications/{app_id}/recharge-orders` | 管理员登录令牌 | 创建免登录充值订单（仅接口下单模式开启时禁用） |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/recharge-orders/{order_id}` | 管理员登录令牌 | 充值订单详情 |
| POST | `/api/v1/admin/open-platform/applications/{app_id}/recharge-orders/{order_id}/verify` | 管理员登录令牌 | 向渠道查询支付结果 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/usage` | 管理员登录令牌 | 用量明细 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/usage/summary` | 管理员登录令牌 | 用量汇总 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/usage/{usage_id}` | 管理员登录令牌 | 用量详情 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/events` | 管理员登录令牌 | 增量事件 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/billing-webhook` | 管理员登录令牌 | 账单推送配置 |
| PUT | `/api/v1/admin/open-platform/applications/{app_id}/billing-webhook` | 管理员登录令牌 | 保存账单推送配置 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/billing-webhook/deliveries` | 管理员登录令牌 | 账单投递结果 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/eligible-users` | 管理员登录令牌 | 可绑定直推用户 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/keys` | 管理员登录令牌 | 应用密钥列表 |
| POST | `/api/v1/admin/open-platform/applications/{app_id}/keys` | 管理员登录令牌 | 签发应用密钥 |
| DELETE | `/api/v1/admin/open-platform/applications/{app_id}/keys/{key_id}` | 管理员登录令牌 | 吊销应用密钥 |
| GET | `/api/v1/admin/open-platform/applications` | 管理员登录令牌 | 应用列表 |
| POST | `/api/v1/admin/open-platform/applications` | 管理员登录令牌 | 直接创建应用 |
| PATCH | `/api/v1/admin/open-platform/applications/{app_id}` | 管理员登录令牌 | 审批或更改应用状态 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/inference-groups` | 管理员登录令牌 | 可用积分模型分组 |
| PUT | `/api/v1/admin/open-platform/applications/{app_id}/inference-group` | 管理员登录令牌 | 选择模型分组 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/inference-group` | 管理员登录令牌 | 获取当前应用已绑定的模型分组 |
| GET | `/api/v1/admin/open-platform/recharge-packages` | 管理员登录令牌 | 列出开放平台充值套餐 |
| POST | `/api/v1/admin/open-platform/recharge-packages` | 管理员登录令牌 | 创建开放平台充值套餐 |
| GET | `/api/v1/admin/open-platform/recharge-packages/{package_id}` | 管理员登录令牌 | 查询充值套餐详情 |
| PATCH | `/api/v1/admin/open-platform/recharge-packages/{package_id}` | 管理员登录令牌 | 修改套餐金额和积分 |
| GET | `/api/v1/admin/open-platform/recharge-orders` | 管理员登录令牌 | 查询开放平台充值订单 |
| POST | `/api/v1/admin/open-platform/recharge-orders/{order_id}/verify` | 管理员登录令牌 | 向支付渠道核验订单 |
| POST | `/api/v1/admin/open-platform/recharge-orders/{order_id}/retry` | 管理员登录令牌 | 重试已付款订单入账 |
| POST | `/api/v1/admin/open-platform/recharge-orders/{order_id}/refund` | 管理员登录令牌 | 发起充值订单退款 |
| POST | `/api/v1/admin/open-platform/recharge-orders/{order_id}/refund/query` | 管理员登录令牌 | 查询充值订单退款结果 |
| GET | `/api/v1/admin/open-platform/applications/{app_id}/video-tasks` | 管理员登录令牌 | 查询视频冻结与恢复状态 |
| POST | `/api/v1/admin/open-platform/applications/{app_id}/video-tasks/{reservation_id}/resolve` | 管理员登录令牌 | 核对未知视频提交 |
| PATCH | `/api/v1/admin/open-platform/recharge-packages/{package_id}/status` | 管理员登录令牌 | 上架或下架套餐 |

## 本人自助操作与第三方登录授权

[OAuth2 应用管理](./oauth2.md)仅允许获取列表及创建编辑应用。以下本人接口以 `/api/v1/user/open-platform/applications/{app_id}` 为前缀，使用本人登录会话。

| 方法 | 后缀 | 用途 |
| --- | --- | --- |
| PATCH | 无 | 更新名称、接口权限，带当前版本 |
| POST | `/activate` | 立即开通历史待审应用 |
| GET | `/inference-groups` | 可选专属积分分组 |
| PUT | `/inference-group` | 提交 `group_id` 绑定分组 |
| POST | `/keys/{key_id}/reveal` | 本人按需查看完整 Key，请勿缓存 |
| GET | `/keys/{key_id}/models` | 查询可用模型 ID |
