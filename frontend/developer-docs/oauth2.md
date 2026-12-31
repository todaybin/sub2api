# 使用 Platform OAuth2 管理模型应用

## 申请权限

在 [Platform 登录应用](https://platform.zoomtk.com/page/developer-platform.html#clients)登记回调地址并申请下表权限。管理员按客户端审核。用户确认后，第三方网站可以操作该用户本人的模型应用。模型应用本身无需审核。

| 请求的 scope | 允许的操作 |
| --- | --- |
| `sub2api:applications:read` | GET 查询本人名下全部模型应用，包括其他客户端创建的应用 |
| `sub2api:applications:write` | POST 创建，PATCH 修改名称和应用权限 |

按[平台登录文档](https://platform.zoomtk.com/page/developer-docs/platform/quick-start)走授权码、PKCE S256、state 和 nonce 校验。授权请求的 `scope` 为 `openid profile` 加上所需的权限，以空格分隔。普通登录可省略 `client_id`，前提是回调地址能唯一确定一个已启用客户端。模型权限必须显式指定已获批准的 `client_id`。拒绝授权时停止流程。

用一次性授权码换取令牌，核对 `scope` 和 `expires_in`。模型应用访问令牌有效期固定为 **7200 秒**，使用期间不会续期。过期后重新获取授权码和令牌。令牌仅由第三方服务端保管，不要使用 ID Token 代替访问令牌。

## 调用接口

以下示例在服务端运行。`ACCESS_TOKEN` 是平台签发的访问令牌。请求地址固定为 `https://ai.zoomtk.com/api/v1/open-platform/oauth2/applications`。

```bash
URL=https://ai.zoomtk.com/api/v1/open-platform/oauth2/applications
curl "$URL" -H "Authorization: Bearer $ACCESS_TOKEN"

# 同一次创建重试时复用相同的请求编号
curl "$URL" -H "Authorization: Bearer $ACCESS_TOKEN" \
  -H 'Content-Type: application/json' -H "Idempotency-Key: $REQUEST_ID" \
  -d '{"name":"商城助手"}'

curl -X PATCH "$URL/10001" -H "Authorization: Bearer $ACCESS_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"version":1,"name":"商城客服","permissions":["app:read","inference"]}'
```

GET 按应用 ID 倒序，每次最多 100 条。下一页用 `?before=末条应用ID`。POST 必填 `name`（1 至 100 字），省略 `mode` 创建智能分组应用，响应的 `smart_routing` 为 true。历史接口显式传入 `shared` 或 `merchant` 时沿用原行为。可选请求头 `Idempotency-Key` 最长 128 字节，重用编号但修改内容会返回 409。

PATCH 需提交当前 `version`。仅支持修改 `name` 和 `permissions`，至少提交一项。权限数组整组替换，空数组关闭全部接口。创建时省略权限默认开启 `app:read`、`inference`、`recharge`、`merchants:manage`、`points:transfer`、`usage:read`、`webhook:manage`。每把 Key 的实际权限为应用权限和自身权限的交集。

成功时 `code` 为 0。创建和修改返回单个应用，列表的 `data` 为相同结构的数组。

```json
{"code":0,"data":{"id":10001,"name":"商城客服","status":"active","permissions":["app:read","inference"],"masked_key":"opk_abcd…8592","version":2}}
```

接口只返回脱敏 Key。密钥查看、复制和删除请使用本人官网或控制台。模型、余额、充值和账单使用[应用密钥](./quick-start.md)。商城绑定需另行取得商家授权。

## 其他服务端示例

下面的示例只请求应用列表。创建和编辑时使用同一令牌，按上面的示例设置 HTTP 方法、JSON 及请求编号。

```python
import os, requests
url = "https://ai.zoomtk.com/api/v1/open-platform/oauth2/applications"
res = requests.get(url, headers={"Authorization": "Bearer " + os.environ["ACCESS_TOKEN"]}, timeout=10)
res.raise_for_status()
print(res.json()["data"])
```

```js
const response = await fetch('https://ai.zoomtk.com/api/v1/open-platform/oauth2/applications', {
  headers: { Authorization: 'Bearer ' + process.env.ACCESS_TOKEN },
  redirect: 'error'
})
if (!response.ok) throw Error('请求失败 ' + response.status)
const apps = (await response.json()).data
```

```php
$ch = curl_init('https://ai.zoomtk.com/api/v1/open-platform/oauth2/applications');
curl_setopt_array($ch, [CURLOPT_RETURNTRANSFER => true, CURLOPT_TIMEOUT => 10,
    CURLOPT_HTTPHEADER => ['Authorization: Bearer ' . getenv('ACCESS_TOKEN')]]);
$body = curl_exec($ch);
if (curl_getinfo($ch, CURLINFO_RESPONSE_CODE) !== 200) throw new RuntimeException('请求失败');
$apps = json_decode($body, true, 32, JSON_THROW_ON_ERROR)['data'];
```

```go
func listApps(ctx context.Context, token string) ([]map[string]any, error) {
    req, err := http.NewRequestWithContext(ctx, "GET", "https://ai.zoomtk.com/api/v1/open-platform/oauth2/applications", nil)
    if err != nil { return nil, err }
    req.Header.Set("Authorization", "Bearer "+token)
    client := http.Client{Timeout: 10*time.Second}
    res, err := client.Do(req)
    if err != nil { return nil, err }
    defer res.Body.Close()
    if res.StatusCode != 200 { return nil, fmt.Errorf("应用列表请求失败 %d", res.StatusCode) }
    var result struct{ Data []map[string]any }
    err = json.NewDecoder(res.Body).Decode(&result)
    return result.Data, err
}
```

## 处理失败

- 401 表示令牌已过期或无效，需要重新授权。用户撤销后停止使用旧令牌。
- 403 表示客户端未获批准、缺少接口权限或未完成 AI 账号关联。按 `reason` 引导用户完成授权。
- 404 表示当前用户不可访问该应用。409 表示版本或幂等请求冲突，重新获取列表核对版本。
- 503 表示令牌校验或应用服务暂不可用，稍后重试。未经确认不得自动更换用户或应用。
