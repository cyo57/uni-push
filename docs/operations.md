# 部署、备份与发布

## 安装前

在 `.env` 中设置唯一的 ADMIN_EMAIL、随机密码、数据库密码及 MASTER_KEY。首次启动后在账号设置中更换邮箱时，需要当前密码和发送到新邮箱的验证码。SMTP 未配置时先保存服务器参数，再更换地址。

平台默认只信任镜像内的官方插件。若需要安装插件包，在部署前独立核验发布者公钥，把公钥的 Base64 文本填入 PLUGIN_PUBLIC_KEY，重新创建应用容器。私钥不应出现在镜像、仓库、备份卷或环境变量中。请将含有凭证的测试渠道与公开演示数据隔离。

在 Podman 容器无法直连外部机器人时可设置 PLUGIN_HTTPS_PROXY。例如 `http://host.containers.internal:7899`，前提是宿主代理可从容器访问。代理只应用于内置进程适配器和钉钉预置域名。自定义 HTTP 请求仍限制为公共地址。构建所用代理独立于运行配置。

## 备份与恢复

```sh
scripts/backup.sh backups/snapshot-01
scripts/restore.sh backups/snapshot-01 restored01
```

- 备份脚本短暂停止应用容器，输出 PostgreSQL 自定义格式转储、Podman 应用卷归档、密钥指纹与校验和，结束后启动应用。非默认项目请设置 COMPOSE_PROJECT_NAME。已有备份目录不会被覆盖。
- 请另外安全保管 .env，尤其是 MASTER_KEY。快照含用户数据、消息、会话及可执行插件，建议在离线介质中加密保存。仅从可信来源恢复，校验和只能检查意外损坏。
- 恢复脚本在新项目中导入数据和应用卷，保留现有部署。使用默认 Compose 卷命名。应用不会自动启动。切换前检查数据库、附件及插件，停止原服务，确认待投递任务可以继续，再运行 `podman compose -p restored01 up -d --build`。请勿同时启动两个包含相同队列的实例。
- 发布前保存一次快照并做恢复演练。安装升级后查看 /readyz、插件事件、队列和最近投递结果。消息投递采用至少一次语义。

## 验证和发布

```sh
make build
go vet ./...
TEST_DATABASE_URL='postgres://user:password@localhost:5432/database' go test -race ./...
SIGNING_KEY="$HOME/unipush-release.key" scripts/package.sh
scripts/images.sh
scripts/manifest.sh
```

前端构建产物由 Go 嵌入。images.sh 为 Linux amd64、arm64 交叉编译静态二进制，manifest.sh 用 Podman 生成本地多架构清单。签名包和公钥在 dist 目录。签名覆盖完整压缩包，每个进程包包含两种架构的适配器。上传时粘贴对应 .sig 文本。不要把 CI 临时密钥当作官方发布密钥。

GitHub Actions 在主分支和拉取请求运行编译、PostgreSQL 集成测试、浏览器冒烟测试和临时密钥打包测试。推送 v 开头的版本标签后，通过测试才会将镜像清单发布至 ghcr.io/cyo57/uni-push。预发布标签不会覆盖 latest。Release 附件由持有离线签名密钥的发布者单独上传，CI 不持有该私钥。

## 上线验收边界

集成测试覆盖队列并发、重复提交、租约恢复、越权拒绝、签名校验、在线切换、插件进程退出、TLS 邮件传输和浏览器流程。外部 SMTP 的认证与送达、真实企微智能机器人和钉钉应用的授权、各组织网络及附件上限需要部署者使用实际服务验收。多架构构建不能替代在目标设备上的运行测试。
