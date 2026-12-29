# UniPush

基于 Go、React、shadcn/ui 和 PostgreSQL 的多用户消息推送服务。用户可复用机器人凭证，创建固定接收目标，并将一组渠道绑定到业务系统的 API Key。

## 本地运行

需要 Podman、Compose provider、OpenSSL 和 GNU Make。在项目根目录执行下面的命令。

```sh
./scripts/init.sh
# 首次启动前编辑 .env，填写自己的 ADMIN_EMAIL
make up
podman compose ps
```

打开 [本地控制台](http://localhost:8080)，使用本机 `.env` 中的 `ADMIN_EMAIL` 和 `ADMIN_PASSWORD`。初始化脚本只填充空白的密码和主密钥。已有数据库不会重新创建管理员，也不会根据环境变量重置密码。

- `make up` 会在检测到本机 HTTP 代理时将构建网络设为 host。应用和数据库继续使用 Compose 网络。无代理时也可以直接执行 `podman compose up -d --build`。
- 使用 `podman compose logs -f unipush` 查看日志，`make down` 停止服务。命名卷 `pgdata` 和 `appdata` 保存数据库、上传的插件和附件。备份时同时保管 `MASTER_KEY`。删除数据卷或更换主密钥可能导致数据丢失。
- 公网部署请配置 HTTPS 反向代理，将 `APP_URL` 设为浏览器实际访问的源，包括协议及非默认端口，不带路径。系统设置里的邮件链接地址也需同步更新。首次启动使用占位邮箱时，先确保有可用的管理员邮箱再开启邮件找回功能。
- 默认关闭注册。在系统设置中配置 SMTP、发件地址并测试，再开放注册。SMTP 默认使用 STARTTLS，也可选隐式 TLS。验证和重置链接有效期为 15 分钟。
- `/healthz` 用于检查 HTTP 服务，`/readyz` 检查数据库连通性。本版本按单实例运行。数据库迁移在服务启动时执行。

## 首次推送

1. 管理员在插件管理中确认插件运行正常。需要接入自定义类型时参照[插件开发与安装](docs/plugins.md)。
2. 进入“我的凭证”，选择插件，保存用户自己的机器人信息。Webhook 凭证先做本地格式检查，实际可达性通过测试消息确认。
3. 进入“推送渠道”选择凭证。群 Webhook 已包含目标，企微 Bot 使用会话 ID，钉钉应用机器人使用 userId 或 openConversationId。可通过“测试”发送真实消息。
4. 新建 API Key，选择一个或多个渠道。请在关闭弹窗前保存密钥。轮换或删除会立即使旧密钥失效。

```sh
export PUSH_URL=http://localhost:8080
read -rs UNIPUSH_KEY
curl "$PUSH_URL/api/v1/messages" \
  -H "Authorization: Bearer $UNIPUSH_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"title":"部署完成","content":"服务已就绪"}'
```

在控制台“接入文档”可查看 Scalar API 文档。四个业务接口都需要同一个 Bearer Key。

| 接口 | 说明 |
| --- | --- |
| GET /api/v1/channels | 查询 Key 的渠道 ID、插件和支持的消息类型 |
| POST /api/v1/messages | 入库成功返回 HTTP 202、message_id 及初始投递结果 |
| GET /api/v1/messages/{id} | 使用创建消息的 Key 查询各渠道投递结果 |
| POST /api/v1/files | multipart/form-data 的 file 字段，返回 file_id |

`channels` 省略时发给全部绑定渠道。传入列表必须是非空且无重复的授权子集。越权请求整体拒绝。某一渠道不支持消息格式时该渠道单独失败。接口返回 202 后应继续查询最终状态，成功表示第三方已受理。

```json
{
  "type": "markdown",
  "title": "运行状态",
  "content": "**数据库** 已恢复",
  "channels": ["替换为渠道 ID"]
}
```

上传图片或文件后，用同一 Key 发送 `{"type":"file","file_id":"…"}` 或 `{"type":"image","file_id":"…"}`。单文件不超过 20 MiB，上传后 24 小时内可提交，渠道可能有更小的限制。钉钉群自定义机器人仅支持外链图片，使用 `{"type":"image","image_url":"https://example.org/photo.png"}`。卡片通过插件 ID 分发给相应渠道。

```json
{
  "type": "card",
  "cards": {
    "wecom-bot": {"card_type":"text_notice","main_title":{"title":"发布通知"}},
    "dingtalk-webhook": {"title":"发布通知","text":"发布完成","singleTitle":"查看","singleURL":"https://example.org"}
  }
}
```

可传 `Idempotency-Key` 请求头。相同 Key 和标识在 24 小时内重复提交相同内容会复用消息 ID，内容冲突返回 409。超限返回 429。临时错误默认延迟约 10、60、300 秒重试。进程中断后，超过租约的任务将重新领取。接收端已成功但响应丢失时，存在重复投递的可能。

## 开发和测试

```sh
make build
# 只在开发用 PostgreSQL 上运行。测试会创建并清理独立 schema。
TEST_DATABASE_URL='postgres://user:password@localhost:5432/database' go test -race ./...
go vet ./...
```

本地工具链使用 Go 1.27.5、Node 26、pnpm 12。平台通过 go:embed 嵌入前端产物，首次直接运行 Go 构建前要先在 web 下执行 `pnpm install --frozen-lockfile && pnpm build`。启动原生服务时，从仓库根目录执行 `bin/server`，传入 `DATABASE_URL`、`MASTER_KEY`、`ADMIN_EMAIL`、`ADMIN_PASSWORD` 和 `APP_URL`。默认服务端口 8080。单独调试前端可在 web 下执行 `pnpm dev`，开发服务器将 API 转发到本机 8080。

在控制台运行期间可执行以下浏览器冒烟测试。测试会创建登录会话并在完成后退出。

```sh
set -a
. ./.env
set +a
cd web
pnpm exec playwright install chromium
pnpm exec playwright test tests/console.spec.ts
```

测试使用模拟插件和内存邮件接收器，不会向真实群组发消息。公开部署前请先在自己的测试群验证机器人权限、消息格式、文件大小、代理和 SMTP 可达性。

更多配置参见[部署、备份、恢复和发布](docs/operations.md)。官方插件发行包、签名及 JSON Schema 示例见[插件开发文档](docs/plugins.md)。
