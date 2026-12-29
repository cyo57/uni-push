import { useState } from "react";
import { Link } from "react-router-dom";
import {
  Send,
  Users,
  CheckCheck,
  Radio,
  KeyRound,
  Activity,
  ArrowUpRight,
} from "lucide-react";
import {
  api,
  admin,
  client,
  useData,
  Table,
  Empty,
  Modal,
  Form,
  Field,
  Badge,
  Button,
  status,
  date,
  Code,
} from "./common";
import { Choices } from "./resources";
export function Dashboard({ global }) {
  const { data: s } = useData(global ? admin + "stats" : "stats", true);
  const { data: creds = [] } = useData("credentials");
  if (!s) return <p>正在加载…</p>;
  const days = s.days || [],
    today = days.at(-1) || {},
    high = Math.max(1, ...days.map((x) => x.Total));
  const stats: any[] = [
    ["今日投递", today.Total || 0, Send],
    [
      "投递成功率",
      today.Total
        ? ((100 * today.Success) / today.Total).toFixed(1) + "%"
        : "—",
      CheckCheck,
    ],
    global ? ["用户总数", s.users, Users] : ["推送渠道", s.channels, Radio],
    global
      ? ["待投递", s.deliveries, Activity]
      : ["API Keys", s.keys, KeyRound],
  ];
  return (
    <>
      <div className="metrics">
        {stats.map(([label, value, Icon]) => (
          <div className="panel" key={label}>
            <div className="row">
              <p>{label}</p>
              <Icon size={18} />
            </div>
            <b>{value}</b>
          </div>
        ))}
      </div>
      <div className="cols">
        <div className="panel">
          <div className="row">
            <h3>投递趋势</h3>
            <small>最近 7 天</small>
          </div>
          <div className="chart">
            {days.map((x) => (
              <div key={x.Day}>
                <div
                  title={x.Day + " · " + x.Total + " 次"}
                  style={{ height: Math.max((x.Total * 85) / high, 1.5) + "%" }}
                >
                  <strong>{x.Total}</strong>
                </div>
                <small>{x.Day}</small>
              </div>
            ))}
          </div>
        </div>
        <div className="panel stack">
          <h3>{global ? "平台资源" : "快速接入"}</h3>
          {(global
            ? [
                [true, "插件管理", "plugins"],
                [true, "用户管理", "users"],
                [true, "系统设置", "settings"],
              ]
            : [
                [creds.length, "配置机器人凭证", "credentials"],
                [s.channels, "创建推送渠道", "channels"],
                [s.keys, "生成 API Key", "keys"],
              ]
          ).map(([done, label, to], i) => (
            <Link className="step" key={to} to={"/" + to}>
              <b>{done ? "✓" : i + 1}</b>
              {label}
              <ArrowUpRight size={16} />
            </Link>
          ))}
        </div>
      </div>
      {s.breakdown?.length > 0 && (
        <div className="panel stack">
          <div className="row">
            <h3>渠道投递占比</h3>
            <small>最近 7 天</small>
          </div>
          {s.breakdown.map((v, i) => {
            const share =
              (100 * v.Total) / s.breakdown.reduce((n, x) => n + x.Total, 0);
            return (
              <div key={i}>
                <div className="row">
                  <strong>{v.Name}</strong>
                  <small>
                    {v.Total} 次 · {share.toFixed(1)}%
                  </small>
                </div>
                <div className="h-2 rounded-full bg-secondary mt-2">
                  <div
                    style={{ width: share + "%" }}
                    className="h-full bg-primary rounded-full"
                  />
                </div>
              </div>
            );
          })}
        </div>
      )}
      <History global={global} recent />
    </>
  );
}
export function History({ global = false, recent = false }) {
  const [item, set] = useState<any>(),
    [query, search] = useState(""),
    [state, filter] = useState(""),
    [channel, choose] = useState(""),
    [pages, page] = useState<string[]>([]);
  const { data: channels = [] } = useData("channels");
  const params = new URLSearchParams({
    q: query,
    status: state,
    channel,
    before: pages.at(-1) || "",
  });
  const { data = [], isError } = useData(
    (global ? admin + "monitor" : "messages") + "?" + params,
    true,
  );
  const list = data.slice(0, recent ? 5 : 50);
  const selected = data.find((x) => x.message_id === item?.message_id) || item;
  return (
    <div className="panel flush">
      {recent ? (
        <div className="row inset">
          <h3>最近消息</h3>
          <Link to={global ? "/monitor" : "/messages"}>查看全部 →</Link>
        </div>
      ) : (
        <div className="actions inset">
          {!global && (
            <>
              <input
                placeholder="搜索标题或正文"
                value={query}
                onChange={(e) => {
                  search(e.target.value);
                  page([]);
                }}
              />
              <select
                aria-label="渠道"
                onChange={(e) => {
                  choose(e.target.value);
                  page([]);
                }}
              >
                <option value="">全部渠道</option>
                {channels.map((c) => (
                  <option key={c.ID} value={c.ID}>
                    {c.Name}
                  </option>
                ))}
              </select>
            </>
          )}
          <select
            aria-label="状态"
            onChange={(e) => {
              filter(e.target.value);
              page([]);
            }}
          >
            <option value="">全部状态</option>
            {Object.entries(status).map(([k, v]) => (
              <option key={k} value={k}>
                {v}
              </option>
            ))}
          </select>
        </div>
      )}
      <Table
        heads={[
          global ? "消息 ID" : "消息",
          "来源",
          "成功 / 总数",
          "状态",
          "创建时间",
          "",
        ]}
        rows={list.map((x) => [
          <strong>{x.body?.title || x.body?.content || x.message_id}</strong>,
          x.key,
          x.success + " / " + x.total,
          <Badge value={x.status} />,
          date(x.created),
          <button onClick={() => set(x)}>详情</button>,
        ])}
        empty={
          <Empty title={isError ? "读取失败" : "暂无消息"}>
            {!global && <Link to="/debug">发送测试消息 →</Link>}
          </Empty>
        }
      />
      {!recent && (pages.length > 0 || data.length === 50) && (
        <div className="actions inset">
          <Button
            variant="outline"
            disabled={!pages.length}
            onClick={() => page(pages.slice(0, -1))}
          >
            上一页
          </Button>
          <Button
            variant="outline"
            disabled={data.length < 50}
            onClick={() => page([...pages, data.at(-1).created])}
          >
            下一页
          </Button>
        </div>
      )}
      {selected && (
        <Modal title="投递详情" close={() => set(null)}>
          <small>{selected.message_id}</small>
          {selected.body && (
            <Code text={JSON.stringify(selected.body, null, 2)} />
          )}
          {selected.deliveries.map((d) => (
            <div className="stack" key={d.ID}>
              <div className="row">
                <strong>{d.channel}</strong>
                <Badge value={d.status} />
              </div>
              <small>
                尝试 {d.attempts} 次 · {d.duration_ms} ms · {d.error_code}
              </small>
              {selected.history?.[d.ID]?.map((attempt, i) => (
                <small key={attempt.ID}>
                  第 {i + 1} 次 · {date(attempt.CreatedAt)} · {attempt.Duration}{" "}
                  ms · {attempt.Code || "成功"}
                </small>
              ))}
            </div>
          ))}
        </Modal>
      )}
    </div>
  );
}
export function Debug() {
  const { data: channels = [] } = useData("channels"),
    [type, set] = useState("text"),
    [external, toggle] = useState(false),
    [result, show] = useState<any>();
  const id = new URLSearchParams(location.search).get("id");
  return (
    <div className="panel narrow">
      <Form
        label="发送消息"
        submit={async (f) => {
          const channels = f.getAll("channels");
          if (!channels.length) throw Error("请至少选择一个渠道");
          let file_id = "";
          if (type === "file" || (type === "image" && !external)) {
            const file = new FormData();
            file.set("file", f.get("file")!);
            file_id = (await api("debug/files", file)).file_id;
          }
          const r = await api("debug/messages", {
            type,
            channels,
            title: f.get("title"),
            content: f.get("content"),
            file_id,
            image_url: f.get("image_url"),
            cards:
              type === "card" ? JSON.parse(String(f.get("cards"))) : undefined,
          });
          show(r);
          client.invalidateQueries();
        }}
      >
        <Choices
          channels={channels.filter((c) => c.Enabled)}
          selected={id ? [id] : []}
        />
        {!channels.length && <Link to="/channels">先创建推送渠道 →</Link>}
        <label>
          消息类型
          <select value={type} onChange={(e) => set(e.target.value)}>
            {["text", "markdown", "image", "file", "card"].map((x, i) => (
              <option value={x} key={x}>
                {["文本", "Markdown", "图片", "文件", "原生卡片"][i]}
              </option>
            ))}
          </select>
        </label>
        <Field title="标题" name="title" optional />
        {type === "card" ? (
          <label>
            卡片 JSON（以插件 ID 为键）
            <textarea name="cards" required rows={8} />
          </label>
        ) : ["file", "image"].includes(type) ? (
          <>
            {type === "image" && (
              <label className="check">
                <input
                  type="checkbox"
                  checked={external}
                  onChange={(e) => toggle(e.target.checked)}
                />
                使用 HTTPS 外链（钉钉群自定义机器人专用）
              </label>
            )}
            {external && type === "image" ? (
              <Field name="image_url" title="图片地址" type="url" />
            ) : (
              <Field name="file" title="附件" type="file" />
            )}
          </>
        ) : (
          <label>
            正文
            <textarea
              rows={7}
              name="content"
              required
              placeholder="输入推送内容…"
            />
          </label>
        )}
      </Form>
      {result && (
        <Modal title="消息已受理" close={() => show(null)}>
          <Code text={result.message_id} />
          <Link to="/messages">查看投递结果 →</Link>
        </Modal>
      )}
    </div>
  );
}
