# 子商户划拨与用量查询

## 选择扣费钱包

- `shared` 总账号扣费。所有调用从应用总钱包扣积分。每次调用可以附带自定义 `external_user_id`，用于查询第三方不同用户的用量。该标识对应的用户无需在本站注册。
- `merchant` 子商户积分。用户通过应用归属用户的现有邀请链接注册，成为他的直推。应用从直推用户中绑定子商户，再从总钱包划拨积分。模型调用从已绑定子商户的钱包扣积分。

计费模式在创建应用时确定。需要同时使用两种方式时创建两个应用。应用钱包、子商户钱包、个人积分钱包分别记账。充值到应用总钱包后，可分配给当前应用已绑定的子商户。收回金额受未冻结可用积分限制。

## 管理子商户与查询独立用量

- 总账户模式可按 `GET /usage?wallet_type=application&external_user_id=客户-001` 查询。客户端对查询参数执行 URL 编码。终端用户只传自己的业务标识，无需注册。
- 子商户模式通过 `GET /users` 取得子商户 ID，通过 `PATCH /users/{merchant_id}` 提交 `{"enabled":false}` 停用或提交 `true` 启用。使用 `GET /users/{merchant_id}/wallet` 查可用积分。
- 子商户扣费明细用 `GET /usage?wallet_type=merchant&merchant_id=25`，汇总用 `GET /usage/summary` 加相同筛选参数。可叠加 `external_user_id`、`model`、`from`、`to`。停用后历史记录可查。
- 划拨和收回使用 `POST /users/{merchant_id}/allocate` 或 `/reclaim`，传 `{"merchant_transfer_no":"transfer-001","points":"100"}`。服务端只在当前应用总钱包和当前应用的已绑定直推子商户之间变更余额。可用积分不足时返回 `INSUFFICIENT_POINTS`，整笔失败。

## 分销返利

已结算模型消费按实扣资产计算一级直推返利，余额返余额，积分返积分。普通密钥按账号归属，总账户模式按应用归属用户，子商户模式按实际扣费的子商户。充值返利同时沿用。返利解冻后由邀请人在个人分销页面领取。积分返利也可由登录用户调用 `POST /api/v1/user/aff/points/claim` 领取。第三方消费账单仍记录原扣费。积分返利上限在后台「设置 → 分销」单独配置，填 0 表示不限额。
