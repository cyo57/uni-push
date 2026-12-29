import { ApiReferenceReact } from "@scalar/api-reference-react";
import "@scalar/api-reference-react/style.css";
import { Code } from "./common";
const response = (description: string) => ({ description });
const spec = {
  openapi: "3.1.0",
  info: { title: "UniPush API", version: "1.0.0" },
  servers: [{ url: location.origin + "/api/v1" }],
  components: {
    securitySchemes: { apiKey: { type: "http", scheme: "bearer" } },
  },
  security: [{ apiKey: [] }],
  paths: {
    "/channels": {
      get: {
        summary: "查询已绑定渠道",
        responses: { 200: response("渠道、插件 ID 及消息能力") },
      },
    },
    "/files": {
      post: {
        summary: "上传附件",
        requestBody: {
          content: {
            "multipart/form-data": {
              schema: {
                type: "object",
                properties: { file: { type: "string", format: "binary" } },
              },
            },
          },
        },
        responses: { 201: response("返回 file_id，24 小时内可引用") },
      },
    },
    "/messages": {
      post: {
        summary: "推送消息",
        description:
          "默认发送到所有已绑定渠道。图片或文件需要 file_id。cards 以插件 ID 为键，值为原生卡片对象。",
        parameters: [
          { name: "Idempotency-Key", in: "header", schema: { type: "string" } },
        ],
        requestBody: {
          content: {
            "application/json": {
              schema: {
                type: "object",
                properties: {
                  type: {
                    type: "string",
                    enum: ["text", "markdown", "file", "image", "card"],
                    default: "text",
                  },
                  title: { type: "string" },
                  content: { type: "string" },
                  image_url: {
                    type: "string",
                    description:
                      "钉钉群自定义机器人专用的 HTTPS 图片链接，替代 file_id",
                  },
                  file_id: { type: "string" },
                  cards: { type: "object" },
                  channels: { type: "array", items: { type: "string" } },
                },
              },
              example: { content: "服务部署完成" },
            },
          },
        },
        responses: {
          202: response("已受理，返回 message_id 和各渠道状态"),
          403: response("渠道未授权"),
          409: response("幂等标识冲突"),
          429: response("超出频率或配额"),
        },
      },
    },
    "/messages/{id}": {
      get: {
        summary: "查询投递结果",
        parameters: [
          {
            name: "id",
            in: "path",
            required: true,
            schema: { type: "string" },
          },
        ],
        responses: { 200: response("返回 status 和 deliveries") },
      },
    },
  },
};
export default function Docs() {
  return (
    <>
      <h3>快速开始</h3>
      <Code
        text={
          "curl " +
          location.origin +
          '/api/v1/messages -H "Authorization: Bearer $UNIPUSH_KEY" -H "Content-Type: application/json" -d \'{"content":"服务部署完成"}\''
        }
      />
      <div className="panel">
        <ApiReferenceReact
          configuration={{
            content: spec,
            showSidebar: false,
            hideClientButton: true,
            telemetry: false,
          }}
        />
      </div>
    </>
  );
}
