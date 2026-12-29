# 插件开发与安装

随镜像提供的四个插件定义在 `plugins/`。内置进程插件共用 `bin/adapter`，各插件单独启动进程。运行时上传的包由服务器公钥校验。只信任经过审查的发布者，子进程与主服务共享容器用户及文件系统，不能作为不可信代码的沙箱。

## 打包

平台使用 ZIP 格式的 .upkg 文件和独立的 Ed25519 签名。签名覆盖整个包。发布私钥应保存在构建机的仓库之外，不能放入容器。

```sh
go run ./cmd/pack keygen "$HOME/unipush-release.key"
```

将输出的 PLUGIN_PUBLIC_KEY 一行填入部署的 .env，重建应用容器。公钥配置完成后，日常插件升级无需重启主服务。

```sh
go run ./cmd/pack "$HOME/unipush-release.key" plugins/dingtalk-webhook.yaml
CGO_ENABLED=0 go build -o bin/adapter ./cmd/adapter
go run ./cmd/pack "$HOME/unipush-release.key" plugins/wecom-bot.yaml bin/adapter
```

打包工具会打印包和 Base64 签名文件的路径。管理员在插件管理中上传文件并粘贴签名。已存在的插件 ID 将执行升级，插件管理器先检查协议和现有配置，再进行握手和切换。上一个版本可回滚。停用会暂停尚未投递的已有任务，新请求会记录该渠道不可用。卸载前需解除引用。卸载会从可用目录移除，保留安装记录供重新安装。

## HTTP 模板

插件包根目录必须包含 manifest.yaml。首版使用内联字段定义，字段值均按字符串传递。字段可选 title、type、optional、options 和 description。credential 定义个人凭证，target 定义固定目标，settings 定义管理员全局参数。

```yaml
id: example-alert
name: 示例通知
version: 1.0.0
protocol: 1
runtime: http
messages: [text]
credential:
  token: {title: 访问令牌, type: password}
target:
  group: {title: 目标群组, type: text}
http:
  url: https://example.org/api/notify
  headers:
    Authorization: 'Bearer {{credential.token}}'
  bodies:
    text: '{"group":"{{target.group}}","text":"{{message.full}}"}'
  success: errcode
```

HTTP 模式发送 HTTPS POST，限制固定主机，禁止跟随重定向及连接本地、私有和链路本地地址。请求体先解析 JSON 再替换字符串，支持 credential、target、settings、message 命名空间。message 提供 title、content、full 和 card。card 占满一个 JSON 字符串值时会替换为对象。success 指定第三方返回的顶层数值字段，0 为成功，未指定时按 HTTP 2xx 判断。钉钉加签示例见 plugins/dingtalk-webhook.yaml。

## 独立进程

设置 runtime 为 process。包内放置与部署目标相符的 bin/linux-amd64/plugin 或 bin/linux-arm64/plugin。打包命令使用当前平台标记，请在目标系统和架构上运行。建议静态链接。

服务以两个位置参数启动插件，依次为 Unix Socket 路径、插件 ID。插件在该路径监听 gRPC，接口定义见 sdk/plugin.proto。Go 实现示例见 cmd/adapter 和 internal/core/testdata/mock.go。

- Handshake 返回 protocol 为字符串 1。Health 成功时不设置 error_code。
- ValidateCredential 和 ValidateChannel 校验凭证和接收目标。Disconnect 用于释放已删除凭证的连接。
- Send 接收固定目标、凭证、全局设置、delivery_id 和消息。附件以内存字节传递，gRPC 接收上限应配置为至少 24 MiB。
- 临时错误设置 retryable。error_code 必须为脱敏错误标识，不得回传任何令牌、URL、消息内容或第三方原始响应。
- 用 credential_id 复用长连接。连接断开后在下次请求重建，升级时先等正在执行的投递退出。

## JSON Schema 表单

除了简写字段，可在 manifest.yaml 中的 schemas.credential、schemas.target、schemas.settings 指定自包含的 JSON Schema 对象。推荐使用 Draft 7，所有属性在根 properties 下声明。相同分组优先使用 schemas 中的定义。服务端执行校验，禁止远程 Schema 加载。字符串按原值传输，整数、布尔、数组和对象在 SDK 的字符串映射中用 JSON 编码。以下示例增加条件必填、范围、枚举和多选。

```yaml
author: Example
icon: bot
description: 多目标告警插件
schemas:
  credential:
    type: object
    additionalProperties: false
    required: [token]
    properties:
      token: {title: 访问密钥, type: string, minLength: 8, writeOnly: true}
  target:
    type: object
    properties:
      enabled: {type: boolean, title: 自定义筛选, default: false}
      levels:
        type: array
        title: 级别
        uniqueItems: true
        items: {type: string, enum: [warning, error, critical]}
      threshold: {type: integer, minimum: 1, maximum: 100}
    if:
      required: [enabled]
      properties: {enabled: {const: true}}
    then:
      required: [levels, threshold]
```

管理台列出每个插件的版本和最近 40 条运行事件。进程插件每 10 秒接受健康检查，退出后由下一次请求或探针拉起。连续重启过快时退避。切换版本前会检查配置、握手和健康状态，完成现有调用后发送 SIGTERM，超时再强制结束。插件返回的错误标识仅允许包含业务错误代码。

可在项目根目录执行 `SIGNING_KEY="$HOME/unipush-release.key" scripts/package.sh` 生成四个双架构兼容的发行包。单次运行打包工具也会在 dist 下写入 .upkg、.upkg.sig 和 PLUGIN_PUBLIC_KEY.txt。
