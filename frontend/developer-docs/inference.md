# 调用模型与传递用户标识

## 查询专属模型

```bash
curl "$BASE_URL/v1/models" -H "Authorization: Bearer $APP_KEY"
```

应用 Key 使用智能分组。系统按应用所有者的有效专属授权和订阅选择分组，目录为空时不会补入公共模型。复制返回的模型 ID，使用原 Key 发送请求。

```bash
curl "$BASE_URL/v1/chat/completions" \
  -H "Authorization: Bearer $APP_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"替换为目录中的模型 ID","messages":[{"role":"user","content":"你好"}]}'
```

## 会员子钱包

服务端先通过 `POST /api/v1/open-platform/accounts` 为会员创建专用账号。查询目录时额外发送 `X-Open-Platform-Account: external`。调用时保留此头，再传对应的 `X-External-User-Id` 与每次调用唯一的 `X-External-Request-Id`。只使用可积分结算的模型。身份无效、额度不足或无可用分组时请求失败，不转扣店主。

## 传递第三方用户标识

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

使用[第三方专用账号密钥](./accounts.md)时，本平台从密钥识别账号和扣费钱包。可省略 `X-External-User-Id`，提供该请求头时必须与账号绑定标识一致。

## 模型协议和请求地址

每种模型协议、异步任务操作、语音执行地址及兼容别名见[完整接口清单](./endpoints.md#inference)。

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
