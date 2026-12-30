# 用户中心与管理员

## 开发者用户中心

用户中心接口前缀为 `/api/v1/user/open-platform`，使用平台用户登录会话。

- GET/POST /applications，查询和立即创建。
- `/applications/{app_id}` 下提供所属应用的管理接口。逐条路径见[完整接口清单](./endpoints.md#developer-account)。
- GET /applications/{app_id}/eligible-users 获取可绑定的直推用户。
- GET/POST /applications/{app_id}/keys，DELETE /applications/{app_id}/keys/{key_id} 管理应用密钥。

## 管理员操作

管理员前缀为 `/api/v1/admin/open-platform`，使用管理员登录会话及对应后台权限。管理员可按原授权代管应用，无法再次查看本人密钥明文，并可使用以下接口。

- POST /applications 直接创建，填写 owner_id、name、purpose、mode。
- PATCH /applications/{app_id} 处理历史申请、停用或启用，填写 status、reason。
- GET /applications/{app_id}/inference-groups 查询可用模型分组。
- PUT /applications/{app_id}/inference-group 保存 group_id。
- GET/POST /recharge-packages，GET/PATCH /recharge-packages/{package_id} 管理积分套餐。管理菜单中的新增套餐只需录入金额和积分，按人民币实付。通过 `PATCH /recharge-packages/{package_id}/status` 上架或下架。
- GET /recharge-orders 查询所有应用充值订单。
- POST /recharge-orders/{order_id}/verify、/retry、/refund、/refund/query 完成查单、重试入账、整单退款及退款确认。

管理员通过 `GET /applications/{app_id}/video-tasks` 查询视频冻结与提交状态。供应商结果未知时，核对后调用 `POST /applications/{app_id}/video-tasks/{reservation_id}/resolve`，传 `reason`，并选择传真实 `task_id` 或 `failure_confirmed: true`。确认任务存在后进入查询与结算流程，确认任务未创建后释放冻结。
