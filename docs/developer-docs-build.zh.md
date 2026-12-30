# 构建和发布 Sub2API 开发文档

文档源码位于 `frontend/developer-docs/`，以该目录作为 VitePress 站点根目录。接口规范以 `frontend/public/open-platform.openapi.json` 为准，文档构建时复制到下载路径。

## 本地预览

在 Sub2API 的 `frontend` 目录执行：

```bash
corepack pnpm@11.9.0 install --frozen-lockfile
corepack pnpm@11.9.0 run docs:dev
```

使用终端显示的地址访问 `/developer-docs/`。可通过 `pnpm run docs:build` 单独构建文档。分配章节时应同步更新 `frontend/developer-docs/.vitepress/config.mts` 的侧栏。

## 随 Sub2API 打包

在 Sub2API 仓库根目录执行：

```bash
cd frontend
corepack pnpm@11.9.0 install --frozen-lockfile
corepack pnpm@11.9.0 run build
cd ../backend
GOWORK=off CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags embed -trimpath -o bin/sub2api-linux-amd64 ./cmd/server
```

`frontend` 的构建命令将 VitePress 产物写入 `backend/internal/web/dist/developer-docs/`。Sub2API 使用 `embed` 标签将管理后台和文档打包进同一个二进制。现有容器和发布流水线的前端构建步骤也会生成文档。

采用反向代理时，将 `/developer-docs` 及其子路径交给同一个 Sub2API 服务。后端负责文档根路径跳转、章节直接访问、静态资源和文档 404。浏览器访问旧链接 `/developer-docs#payment` 后会保留支付章节锚点。

## 上线验收

- 打开首页三种样式下的「开发接入文档」，应进入 VitePress。
- 直接访问并刷新 `/developer-docs/payment`，确认目录、代码复制按钮和本地搜索可用。手机端可打开章节菜单。
- 下载 `/developer-docs/open-platform.openapi.json`，核对文件与本次发布提交的接口规范一致。
- 在语音中转后台选择供应商和能力，从下拉框添加两个供应商账号，调整顺序后保存并重新打开。分别用状态、授权分组、平台和能力组合筛选。
- 使用测试账号开始语音会话，核对主账号停用或并发用满时命中后备账号。按 API Key 的归属核对扣费钱包、实际时长及计费时长。

## 模型应用自助开通与授权部署

公开契约见 [OAuth2 应用管理](../frontend/developer-docs/oauth2.md) 和 [模型调用](../frontend/developer-docs/quick-start.md)。

1. 先为 Gateway 和 Sub2API 注入相同的 `ZOOMTK_SUB2API_INTROSPECTION_SECRET`（至少 32 字符）。仅服务间校验使用，禁止下发给 OAuth2 客户端。配置已有官网签名集成及 Redis，核对 AI 账号关联和个人部署标识。
2. 单独为 Sub2API 注入 `SUB2API_APPLICATION_KEY_ENCRYPTION_KEY`，使用 32 字节随机值的 64 位十六进制编码。各实例保持一致并独立备份。缺失时创建应用和新增 Key 会失败。不直接替换该值，轮换须先安排历史密文重加密和验证。原仅保存哈希的 Key 可继续鉴权，无法恢复明文，需要展示时请新增 Key 并在替换后吊销旧 Key。
3. 按仓库迁移顺序执行 Gateway 的 `20261230_000001_portal_sub2api` 和 AI 服务的 `279_open_platform_self_service.sql`。先发布服务端，再发布前端、文档与官网模板。核对普通登录、单项授权、过期重授权及撤销。禁止在日志中记录访问令牌、完整 Key 和授权回调参数。
4. 验证首把密钥、本人显示与复制、专属模型目录及实际调用。历史公共分组暂停调用，需要所有者重新选择专属分组。没有专属分组时仍可创建应用与 Key。历史待审应用由所有者点击“立即开通”，已驳回和停用的应用不自动启用。
