# 钱包与用量

智能分组应用通过同一把 Key 支持账号结算和会员子钱包。详见[模型调用](./inference.md)。钱包、充值和账单从[应用财务](https://ai.zoomtk.com/open-platform/finance)进入。新智能应用不创建总钱包。应用所有者按个人积分、余额或订阅结算。历史钱包、订单和流水保留，余额不自动迁移。

## 个人积分划拨

店主先启用应用，再单独确认积分划拨。应用须开放 `points:transfer`。本店后台只使用独立签发的 `owner:allocate` Key，通过 HTTPS Bearer 调用以下相对 `/api/v1/open-platform` 的接口。普通应用 Key、运行 Key 和管理令牌均不能执行此操作。

- 下单前调用 `GET /owner-allocations/check?points=100` 查询 `sufficient`，仅作预检，不冻结积分。
- `POST /owner-allocations` 提交 `{"action":"allocate","merchant_id":123,"merchant_transfer_no":"order-101","points":"100"}`。从所有者未预留的个人积分转入同应用外部会员子钱包。
- `GET /owner-allocations?merchant_transfer_no=order-101` 按业务号查询。网络超时时使用原单号及原参数重试。同应用同号更改会员或金额会冲突。
- 退款前使用同一参数将 `action` 改为 `cancel`。只有 `status=cancelled` 可退款，后续重试无法划拨。`allocated` 表示已经到账，禁止退款。

## 历史应用的计费模式

应用创建时固定选择 `shared` 或 `merchant`。这个选择决定模型请求从哪个开放平台钱包扣积分，不改变模型分组、上游路由或模型单价。应用密钥的权限范围独立配置，只有获得 `inference` 权限的密钥才能调用模型。

| 对比项 | 总账户模式 `shared` | 子商户模式 `merchant` |
| --- | --- | --- |
| 适用场景 | 你的平台统一结算，按自定义终端用户标识统计成本 | 为直推用户或第三方专用账号分配积分，并分别核算用量 |
| 使用对象 | 你的平台中的业务用户，不要求在本站注册 | 已绑定的本站直推用户，或通过应用接口开设的第三方专用账号 |
| 每次调用如何标记 | 可通过 `X-External-User-Id` 传入自定义标识，便于区分终端用户 | 直推用户通过 `X-External-User-Id` 传绑定标识。第三方专用账号由模型密钥识别 |
| 实际扣款钱包 | 应用总钱包 | 对应子商户的钱包 |
| 积分来源 | 充值进入应用总钱包后直接用于调用 | 充值进入应用总钱包，再由应用总钱包划拨给本应用子商户 |
| 余额不足时 | 应用总钱包没有足够可用积分，请求不能完成结算 | 对应子商户没有足够可用积分，请求不能完成结算。应用总钱包有积分时，可先划拨给该子商户 |
| 如何查用量 | 按 `external_user_id` 筛选应用总钱包账单 | 按 `merchant_id` 查某个子商户，也可再按 `external_user_id` 筛选 |

`shared` 模式的 `external_user_id` 只用于标记第三方用量。系统保存并在用量、事件和支付订单数据中返回原始标识。中文标识按 UTF-8 百分号编码传入请求头，账单返回原始字符串。编码示例见[模型调用指南](./inference.md)。

已有直推子商户使用本站账号及应用绑定标识。子商户通过应用所有者的邀请链接注册后，可由应用绑定。绑定时指定 `external_user_id`，后续模型请求使用同一标识。停用子商户会阻止其后续调用，但保留历史账单。划拨和收回只能发生在同一个应用的总钱包与其已绑定子商户钱包之间，不能跨应用转账。收回受子商户未冻结可用积分限制。

`merchant` 应用还可以通过[第三方专用账号接口](./accounts.md)开户。账号独立于本站登录身份，使用账号专用模型密钥消费已划拨积分。

两种模式均从后台已上架的人民币积分套餐购买积分，付款人无需登录本站，支付成功后积分进入应用总钱包。`shared` 可直接使用。`merchant` 需继续划拨到子商户钱包。应用充值订单可附带 `external_user_id` 供第三方对账，但不会改变入账钱包。

## 按钱包查询用量

开放平台 API 前缀为 `/api/v1/open-platform`。以下查询使用带 `usage:read` 权限的应用密钥。

- `GET /usage?wallet_type=application` 查询应用总钱包的模型扣费。加上 `external_user_id=customer-001` 可只查看该终端用户的记录。
- `GET /usage?wallet_type=merchant&merchant_id=25` 查询指定子商户的模型扣费。总钱包的充值、划拨和收回记录通过 `GET /wallet/ledger` 查询，需要 `app:read` 权限。
- 相同过滤条件也可用于 `GET /usage/summary`。可叠加 `external_user_id`、`model`、`from`、`to`。时间使用 RFC3339，查询参数按 URL 规则编码。
- 不传 `wallet_type` 时查询本应用所有钱包的用量。指定 `wallet_type=merchant` 时必须同时传 `merchant_id`。

## 子商户管理与划拨

子商户模式通过 `GET /users` 查询应用内子商户，通过 `PATCH /users/{merchant_id}` 提交 `{"enabled":true}` 启用或提交 `{"enabled":false}` 停用。使用 `GET /users/{merchant_id}/wallet` 查询余额，`GET /users/{merchant_id}/ledger` 查询该钱包流水。

使用 `POST /users/{merchant_id}/allocate` 从应用总钱包划拨，或使用 `POST /users/{merchant_id}/reclaim` 收回。两者都需要 `points:transfer` 权限，请求体例如 `{"merchant_transfer_no":"transfer-001","points":"100"}`。编号在当前应用内唯一，重试时复用编号和原参数。划拨时总钱包的可用积分不足，或收回时子商户的可用积分不足，均返回 `INSUFFICIENT_POINTS`，两个钱包都不会发生变动。

## 分销返利

已结算模型消费按实扣资产计算一级直推返利，余额返余额，积分返积分。普通密钥按账号归属，总账户模式按应用归属用户，子商户模式按实际扣费的子商户。充值返利同时沿用。返利解冻后由邀请人在个人分销页面领取。积分返利也可由登录用户调用 `POST /api/v1/user/aff/points/claim` 领取。第三方专用账号没有本站邀请关系，其积分消费沿用应用归属用户的直推关系。第三方消费账单仍记录原扣费。积分返利上限在后台「设置 → 分销」单独配置，填 0 表示不限额。
