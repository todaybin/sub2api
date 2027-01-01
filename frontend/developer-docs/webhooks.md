# 回调验签与账单补拉

## 配置接收地址

使用 `PUT /billing-webhook` 保存 `{"url":"https://第三方域名/billing","enabled":true}`。首次启用或修改配置时保存响应中的 `secret`。后续查询仅返回地址及启用状态。更新配置会轮换签名密钥并取消旧配置下等待投递的任务。

每个事件包括 `event_id`、`event_type`、`app_id`、`created_at`、`data`。类型包括 `usage.settled`、`recharge.credited`、`recharge.allocated`、`recharge.refunded`。`recharge.credited` 可能带有 `allocation_pending: true`，表示已入总钱包但尚未划拨。待处理订单补划成功后发送 `recharge.allocated`。正常自动划拨随入账一起完成。

新生成的 `usage.settled` 事件在 `data.wallet_type` 中标记扣款钱包。`merchant` 类型同时返回 `data.merchant_id` 和原始 `data.external_user_id`，用于识别直推子商户或第三方专用账号。`application` 类型对应总钱包；`owner` 对应智能分组个人结算，`points` 为实际扣除的个人积分，使用余额或订阅时为零。历史事件可能没有这些字段。

调用方为每轮请求生成唯一 `X-External-Request-Id`，通过 `data.metadata.external_request_id` 关联，按应用和 `usage_id` 去重。推送遗漏时用 `GET /usage?wallet_type=owner&external_user_id=业务标识` 补查，也可通过 `/usage/summary` 汇总或 `/events` 按游标补拉。每次提问包含多轮调用时，待各轮结算后再按本地价格合并计费。

## 验证签名

签名头为 `X-Webhook-Timestamp` 和 `X-Webhook-Signature`。签名内容为时间戳字符串加 `.` 再加原始请求正文，使用回调密钥计算 HMAC-SHA256，输出十六进制。验签须使用原始字节，并检查时间戳时效，使用标准库的恒定时间比较函数。重试时事件编号保持一致，投递时间戳和签名重新生成。

## 确认接收与失败重试

第三方保存业务处理结果后返回 HTTP 200，正文精确为 `success`。包含换行或额外 JSON 的响应会继续重试。第三方按 `event_id` 去重，重复事件确认已处理后同样返回 `success`。

首次立即入队投递。每次失败后按 1、5、10、20、30、60、120、240 分钟继续等待，此后每次间隔翻倍。总共最多投递 20 次，包含首次。后台持久化次数、下次投递时间和租约。第 20 次仍未确认后状态为 `exhausted`。

## 补拉事件

使用 `GET /events?after=0` 拉取事件，持久化 `next_cursor` 后继续请求，直到 `has_more=false`。主动推送与拉取共享事件编号，可用于补账。
