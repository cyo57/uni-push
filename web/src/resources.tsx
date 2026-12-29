import { SchemaFields } from "./schema";
import { useState } from "react";
import { Link } from "react-router-dom";
import {
  Plus,
  Box,
  Bot,
  MessagesSquare,
  Send,
  Upload,
  Radio,
  Trash2,
  SquarePen,
} from "lucide-react";
import {
  client,
  api,
  useData,
  admin,
  Modal,
  Form,
  Field,
  Button,
  fields,
  extract,
  Badge,
  Table,
  Empty,
  Code,
  date,
} from "./common";
const refresh = () => client.invalidateQueries();
async function action(path, body: any = {}, method = "POST") {
  try {
    await api(path, body, method);
    refresh();
  } catch (e: any) {
    alert(e.message);
  }
}
export function Choices({ channels, selected = [] }: any) {
  return (
    <fieldset>
      <legend>推送渠道</legend>
      {channels.map((c) => (
        <label className="check" key={c.ID}>
          <input
            type="checkbox"
            name="channels"
            value={c.ID}
            defaultChecked={selected.includes(c.ID)}
          />
          {c.Name}
          <small>{c.PluginID}</small>
        </label>
      ))}
    </fieldset>
  );
}
export function Resources({ kind, rate }) {
  const items = useData(kind),
    { data: plugins = [] } = useData("plugins"),
    { data: creds = [] } = useData("credentials"),
    { data: channels = [] } = useData("channels");
  const [edit, set] = useState<any>(),
    [id, pick] = useState(""),
    [secret, reveal] = useState("");
  const key = kind === "keys",
    cr = kind === "credentials",
    label = key ? "Key" : cr ? "凭证" : "渠道";
  const start = (x) => {
    pick((cr ? x.PluginID : x.CredentialID) || "");
    set(x);
  };
  const byID = (id) => plugins.find((p) => p.info.id === id)?.info;
  const cred = (id) => creds.find((x) => x.ID === id);
  const m = byID(cr ? id : cred(id)?.PluginID);
  const prerequisite =
    key && !channels.length
      ? "channels"
      : !key && !cr && !creds.length
        ? "credentials"
        : "";
  const options = cr
    ? plugins
        .filter((p) => p.enabled)
        .map((p) => ({ value: p.info.id, name: p.info.name }))
    : creds.map((x) => ({ value: x.ID, name: x.Name }));
  const add = prerequisite ? (
    <Link to={"/" + prerequisite}>请先创建{key ? "渠道" : "凭证"} →</Link>
  ) : (
    <Button onClick={() => start({ Enabled: true })}>
      <Plus />
      新建{label}
    </Button>
  );
  return (
    <>
      <div className="row">
        <p>
          {key
            ? "每个 Key 可绑定多个渠道，仅在创建和轮换时显示完整密钥。"
            : cr
              ? "同一机器人凭证可以用于多个接收目标。"
              : "每个渠道对应一个固定的群聊或个人。"}
        </p>
        {add}
      </div>
      <div className="panel flush">
        <Table
          heads={[
            "名称",
            key ? "绑定渠道" : cr ? "渠道插件" : "凭证",
            key ? "每分钟限额" : cr ? "创建时间" : "渠道插件",
            ...(cr ? [] : ["状态"]),
            "操作",
          ]}
          rows={(items.data || []).map((x) => [
            <div>
              <strong>{x.Name}</strong>
              <small>{key ? x.Prefix + "…" : x.ID}</small>
            </div>,
            key
              ? x.Channels.map(
                  (id) => channels.find((c) => c.ID === id)?.Name,
                ).join("、")
              : cr
                ? byID(x.PluginID)?.name
                : cred(x.CredentialID)?.Name,
            key ? x.Rate : cr ? date(x.CreatedAt) : byID(x.PluginID)?.name,
            ...(cr
              ? []
              : [
                  <Badge
                    value={
                      x.Expires && new Date(x.Expires) < new Date()
                        ? "expired"
                        : x.Enabled
                    }
                  />,
                ]),
            <div className="actions">
              {key && (
                <button
                  onClick={async () => {
                    if (confirm("轮换后旧 Key 立即失效，确认轮换？")) {
                      try {
                        const v = await api(kind, { ...x, Rotate: true });
                        reveal(v.secret);
                        refresh();
                      } catch (e: any) {
                        alert(e.message);
                      }
                    }
                  }}
                >
                  轮换
                </button>
              )}
              {!key && !cr && <Link to={"/debug?id=" + x.ID}>测试</Link>}
              {!cr && (
                <button
                  onClick={() => action(kind, { ...x, Enabled: !x.Enabled })}
                >
                  {x.Enabled ? "停用" : "启用"}
                </button>
              )}
              <button title="编辑" onClick={() => start(x)}>
                <SquarePen size={16} />
              </button>
              <button
                title="删除"
                onClick={() =>
                  confirm("确认删除 " + x.Name + "？") &&
                  action(kind + "/" + x.ID, undefined, "DELETE")
                }
              >
                <Trash2 size={16} />
              </button>
            </div>,
          ])}
          empty={
            <Empty title={items.isLoading ? "正在加载…" : "还没有" + label} />
          }
        />
      </div>
      {edit && (
        <Modal
          title={(edit.ID ? "编辑" : "新建") + label}
          close={() => set(null)}
        >
          <Form
            label={cr ? "校验并保存" : "保存"}
            submit={async (f) => {
              const v = await api(kind, {
                ID: edit.ID,
                Name: f.get("Name"),
                Enabled: edit.Enabled,
                PluginID: cr ? id : undefined,
                CredentialID: !cr ? id : undefined,
                Secret: extract(f, "s."),
                Target: extract(f, "t."),
                Channels: f.getAll("channels"),
                Rate: Number(f.get("Rate")),
                Expires: f.get("expires")
                  ? new Date(String(f.get("expires"))).toISOString()
                  : null,
              });
              set(null);
              if (v.secret) reveal(v.secret);
              refresh();
            }}
          >
            <Field name="Name" title="名称" value={edit.Name} />
            {key ? (
              <>
                <Field
                  name="Rate"
                  type="number"
                  min={1}
                  max={rate}
                  value={edit.Rate || rate}
                  title={"每分钟请求上限（最多 " + rate + "）"}
                />
                <Field
                  name="expires"
                  type="datetime-local"
                  title="过期时间"
                  optional
                  value={
                    edit.Expires
                      ? new Date(
                          +new Date(edit.Expires) -
                            new Date().getTimezoneOffset() * 60000,
                        )
                          .toISOString()
                          .slice(0, 16)
                      : ""
                  }
                />
                <Choices channels={channels} selected={edit.Channels} />
              </>
            ) : (
              <>
                <label>
                  {cr ? "选择插件" : "选择凭证"}
                  <select
                    value={id}
                    onChange={(e) => pick(e.target.value)}
                    disabled={cr && !!edit.ID}
                    required
                  >
                    <option value="">请选择</option>
                    {options.map((o) => (
                      <option key={o.value} value={o.value}>
                        {o.name}
                      </option>
                    ))}
                  </select>
                </label>
                {m && (
                  <div className="stack" key={id}>
                    <small>支持 {m.messages.join(" / ")}</small>
                    {cr && edit.ID && <small>编辑时请重新填写完整凭证。</small>}
                    {m.schemas?.[cr ? "credential" : "target"] ? (
                      <SchemaFields
                        schema={m.schemas[cr ? "credential" : "target"]}
                        prefix={cr ? "s." : "t."}
                        values={cr ? {} : edit.Target}
                      />
                    ) : (
                      fields(
                        cr ? m.credential : m.target,
                        cr ? "s." : "t.",
                        cr ? {} : edit.Target,
                      )
                    )}
                  </div>
                )}
              </>
            )}
          </Form>
        </Modal>
      )}
      {secret && (
        <Modal title="请妥善保存你的 Key" close={() => reveal("")}>
          <p>关闭后无法再次查看。</p>
          <Code text={secret} />
          <Link to="/docs">查看接入文档 →</Link>
        </Modal>
      )}
    </>
  );
}
export function Plugins() {
  const { data: list = [] } = useData("plugins", true),
    [edit, set] = useState<any>();
  return (
    <>
      <div className="row">
        <p>管理渠道能力和运行版本，插件变更将影响所有用户。</p>
        <Button onClick={() => set({})}>
          <Upload />
          安装插件
        </Button>
      </div>
      <div className="cards">
        {list.map(
          ({
            info: m,
            enabled,
            count,
            healthy,
            rollback,
            removed,
            versions,
            events,
            active,
          }) => {
            const Icon =
              { bot: Bot, messages: MessagesSquare, radio: Radio, send: Send }[
                m.icon
              ] || Box;
            const path = admin + "plugins/" + m.id + "/";
            return (
              <article className="panel" key={m.id}>
                <div className="row">
                  <div className="symbol">
                    <Icon />
                  </div>
                  <Badge
                    value={
                      removed
                        ? "已卸载"
                        : enabled
                          ? healthy
                            ? "运行正常"
                            : "failed"
                          : false
                    }
                  />
                </div>
                <h3>{m.name}</h3>
                <small>{m.description}</small>
                <p>
                  {m.id} · v{m.version} · {m.author || "未知作者"}
                </p>
                <p>
                  {m.runtime === "http" ? "HTTP 模板" : "独立进程"} · {count}{" "}
                  个渠道
                </p>
                <div className="actions">
                  {m.messages.map((t) => (
                    <span className="tag" key={t}>
                      {t}
                    </span>
                  ))}
                </div>
                <div className="actions border-t pt-4">
                  <button
                    onClick={() =>
                      action(path + (enabled ? "disable" : "enable"))
                    }
                  >
                    {removed ? "重新安装" : enabled ? "停用" : "启用"}
                  </button>
                  {(m.settings || m.schemas?.settings) && (
                    <button onClick={() => set(m)}>配置</button>
                  )}
                  <button
                    onClick={() =>
                      set({ details: true, m, versions, events, active })
                    }
                  >
                    版本与日志
                  </button>
                  {rollback && (
                    <button
                      onClick={() =>
                        confirm("确认回滚？") && action(path + "rollback")
                      }
                    >
                      回滚
                    </button>
                  )}
                  {!removed && (
                    <button
                      onClick={() =>
                        confirm("卸载该插件？版本将保留，可重新安装。") &&
                        action(path + "remove")
                      }
                    >
                      卸载
                    </button>
                  )}
                </div>
              </article>
            );
          },
        )}
      </div>
      {edit?.details ? (
        <Modal title={edit.m.name} close={() => set(null)}>
          <p>{edit.m.description}</p>
          <h3>已安装版本</h3>
          {edit.versions.map((v) => (
            <small key={v.ID}>
              v{v.Version} · {date(v.CreatedAt)}{" "}
              {v.ID === edit.active ? " · 当前" : ""}
            </small>
          ))}
          <h3>运行日志</h3>
          {edit.events.length ? (
            edit.events.map((v) => (
              <small key={v.ID}>
                {date(v.CreatedAt)} · {v.Detail}
              </small>
            ))
          ) : (
            <p>暂无事件</p>
          )}
        </Modal>
      ) : (
        edit && (
          <Modal
            title={edit.id ? "配置插件" : "安装或升级插件"}
            close={() => set(null)}
          >
            <Form
              submit={async (f) => {
                await api(
                  admin +
                    "plugins/" +
                    (edit.id ? edit.id + "/settings" : "new/install"),
                  edit.id
                    ? extract(f, edit.schemas?.settings ? "cfg." : "")
                    : f,
                );
                set(null);
                refresh();
              }}
            >
              {edit.id ? (
                edit.schemas?.settings ? (
                  <SchemaFields schema={edit.schemas.settings} prefix="cfg." />
                ) : (
                  fields(edit.settings)
                )
              ) : (
                <>
                  <Field
                    title="插件包"
                    type="file"
                    name="package"
                    accept=".upkg"
                  />
                  <Field title="发布签名（Base64）" name="signature" />
                  <small>仅接受由服务器信任的发布密钥签名的插件。</small>
                </>
              )}
            </Form>
          </Modal>
        )
      )}
    </>
  );
}
export function Admin({ kind }) {
  const path = admin + kind,
    { data } = useData(path),
    [q, search] = useState(""),
    [edit, set] = useState<any>();
  if (!data) return <p>正在加载…</p>;
  if (kind === "audit")
    return (
      <div className="panel flush">
        <Table
          heads={["时间", "账号", "操作路径", "来源 IP", "操作对象", "响应码"]}
          rows={data.map((x) => [
            date(x.CreatedAt),
            x.Actor,
            x.Action,
            x.IP,
            <span title={x.Target}>{x.Target}</span>,
            x.Result,
          ])}
        />
      </div>
    );
  if (kind === "users")
    return (
      <>
        <Field
          title="搜索用户"
          optional
          placeholder="输入邮箱"
          onChange={(e) => search(e.target.value)}
        />
        <div className="panel flush">
          <Table
            heads={[
              "邮箱",
              "角色",
              "注册时间",
              "渠道",
              "今日 / 总消息",
              "每日额度",
              "状态",
              "操作",
            ]}
            rows={data
              .filter((x) => x.Email.includes(q))
              .map((x) => [
                x.Email,
                x.Admin ? "管理员" : "用户",
                date(x.CreatedAt),
                x.Channels,
                x.Today + " / " + x.Messages,
                x.Quota || "不限",
                <Badge value={!x.Disabled} />,
                !x.Admin && <button onClick={() => set(x)}>管理</button>,
              ])}
          />
        </div>
        {edit && (
          <Modal title={edit.Email} close={() => set(null)}>
            <Form
              submit={async (f) => {
                await api(path, {
                  ID: edit.ID,
                  Quota: Number(f.get("quota")),
                  Disabled: f.has("disabled"),
                });
                set(null);
                refresh();
              }}
            >
              <Field
                title="每日额度（0 为不限）"
                name="quota"
                type="number"
                min="0"
                value={edit.Quota}
              />
              <label className="check">
                <input
                  type="checkbox"
                  name="disabled"
                  defaultChecked={edit.Disabled}
                />
                禁用账号
              </label>
            </Form>
          </Modal>
        )}
      </>
    );
  return (
    <div className="panel narrow">
      <Form
        submit={async (f, btn) => {
          const Test = btn?.name === "test";
          await api(path, {
            ...extract(f),
            Rate: +String(f.get("Rate")),
            Retention: +String(f.get("Retention")),
            Port: +String(f.get("Port")),
            Registration: f.has("Registration"),
            SSL: f.has("SSL"),
            Test,
          });
          refresh();
          alert(Test ? "测试邮件已发送" : "配置已保存");
        }}
      >
        <h3>站点与注册</h3>
        {["Name", "URL", "Rate", "Retention"].map((k, i) => (
          <Field
            key={k}
            name={k}
            title={
              [
                "站点名称",
                "邮件链接地址",
                "单 Key 每分钟请求上限",
                "消息保留天数",
              ][i]
            }
            value={data[k]}
            type={i > 1 ? "number" : i ? "url" : "text"}
          />
        ))}
        <label className="check">
          <input
            type="checkbox"
            name="Registration"
            defaultChecked={data.Registration}
          />
          允许新用户注册
        </label>
        <h3>SMTP 邮件服务</h3>
        {["Host", "Port", "Username", "Secret", "From"].map((k, i) => (
          <Field
            key={k}
            name={k}
            title={
              ["服务器", "端口", "用户名", "密码（留空保持原值）", "发件地址"][
                i
              ]
            }
            type={i === 1 ? "number" : i === 3 ? "password" : "text"}
            optional={i !== 1}
            value={data[k]}
          />
        ))}
        <label className="check">
          <input type="checkbox" name="SSL" defaultChecked={data.SSL} />
          使用隐式 TLS（默认 STARTTLS）
        </label>
        <Button name="test" variant="outline">
          发送测试邮件
        </Button>
      </Form>
    </div>
  );
}
