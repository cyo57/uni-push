import "./style.css";
import { useEffect, useState, lazy, Suspense } from "react";
import { createRoot } from "react-dom/client";
import {
  BrowserRouter,
  Link,
  useLocation,
  useNavigate,
} from "react-router-dom";
import { QueryClientProvider } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { z } from "zod";
import {
  Send,
  PanelsTopLeft,
  Radio,
  ShieldCheck,
  KeyRound,
  MessagesSquare,
  Terminal,
  BookOpen,
  Blocks,
  Users,
  Activity,
  Settings2,
  ScrollText,
  LogOut,
  PanelLeft,
  ArrowRight,
  Sun,
  Moon,
  Monitor,
  ChartColumn,
  UserRound,
  Webhook,
  Bot,
  Bell,
  Mail,
  Network,
  ChevronRight,
} from "lucide-react";
import {
  api,
  client,
  useData,
  Form,
  Field,
  Input,
  Button,
  Mark,
  admin,
} from "./common";
import { Resources, Plugins, Admin } from "./resources";
import { History, Dashboard, Debug } from "./messages";
const Docs = lazy(() => import("./docs"));
const nav: any[] = [
  [
    "工作空间",
    ["home", "工作台", PanelsTopLeft],
    ["credentials", "我的凭证", ShieldCheck],
    ["channels", "推送渠道", Radio],
    ["keys", "API Keys", KeyRound],
  ],
  [
    "开发者",
    ["messages", "消息记录", MessagesSquare],
    ["debug", "在线调试", Terminal],
    ["docs", "接入文档", BookOpen],
  ],
  [
    "平台管理",
    ["stats", "平台概览", ChartColumn],
    ["plugins", "插件管理", Blocks],
    ["users", "用户管理", Users],
    ["monitor", "投递监控", Activity],
    ["audit", "审计日志", ScrollText],
    ["settings", "系统设置", Settings2],
  ],
];
function Brand({ site }) {
  return (
    <div className="brand">
      <Mark />
      {site?.name || "UniPush"}
    </div>
  );
}
function Login({ site }) {
  const params = new URLSearchParams(location.search);
  const [mode, change] = useState(params.has("token") ? "finish" : "login"),
    [error, set] = useState(""),
    [msg, note] = useState("");
  const {
    register,
    handleSubmit,
    formState: { isSubmitting },
  } = useForm();
  function go(x) {
    change(x);
    set("");
    note("");
    history.replaceState({}, "", location.pathname);
  }
  const title = {
    login: "登录控制台",
    register: "创建账号",
    reset: "找回密码",
    finish: "设置密码",
  }[mode];
  return (
    <main className="login">
      <div className="intro">
        <Brand site={site} />
        <div className="graphic" aria-hidden>
          <svg viewBox="0 0 480 300">
            <g fill="none" stroke="currentColor" strokeWidth="1.5">
              {[42, 150, 258].map((y) => (
                <path
                  key={y}
                  d={
                    "M48 " +
                    y +
                    " H112 Q140 " +
                    y +
                    " 161 " +
                    (y === 42 ? 80 : y === 150 ? 150 : 220) +
                    " L190 150 H290 L319 " +
                    (y === 42 ? 80 : y === 150 ? 150 : 220) +
                    " Q340 " +
                    y +
                    " 368 " +
                    y +
                    " H432"
                  }
                />
              ))}
            </g>
          </svg>
          {[Terminal, Network, Webhook, Bot, Mail, Bell].map((Icon, i) => (
            <i
              key={i}
              style={{
                left: i < 3 ? "10%" : "90%",
                top: 14 + 36 * (i % 3) + "%",
              }}
            >
              <Icon size={24} />
            </i>
          ))}
          <b>
            <Mark />
          </b>
        </div>
        <div>
          <h1>一次推送，多端送达</h1>
          <p>集中管理推送渠道，追踪每一次消息投递。</p>
        </div>
      </div>
      <section>
        <div>
          <Brand site={site} />
          <h1>{title}</h1>
          <p>
            {mode === "login"
              ? "使用邮箱和密码访问你的工作空间。"
              : mode === "finish"
                ? "请设置至少 10 个字符的密码。"
                : "我们将发送一封带有验证链接的邮件。"}
          </p>
          <form
            onSubmit={handleSubmit(async (v) => {
              set("");
              note("");
              try {
                if (mode !== "finish" && !z.email().safeParse(v.email).success)
                  throw Error("请输入有效邮箱");
                if (mode === "login") {
                  const u = await api("/api/auth/login", v);
                  client.clear();
                  client.setQueryData(["me"], u);
                  location.replace("/home");
                } else if (mode === "finish") {
                  await api("/api/auth/finish", {
                    ...v,
                    token: params.get("token"),
                  });
                  go("login");
                  note("密码已设置，请登录。");
                } else {
                  await api("/api/auth/email", { ...v, kind: mode });
                  note("请求已提交，请查看邮箱。");
                }
              } catch (e: any) {
                set(e.message);
              }
            })}
          >
            {mode !== "finish" && (
              <label>
                邮箱地址
                <Input
                  type="email"
                  autoComplete="email"
                  placeholder="you@example.com"
                  required
                  {...register("email")}
                />
              </label>
            )}
            {(mode === "login" || mode === "finish") && (
              <label>
                <span className="row">
                  密码
                  {mode === "login" && (
                    <button type="button" onClick={() => go("reset")}>
                      忘记密码？
                    </button>
                  )}
                </span>
                <Input
                  type="password"
                  placeholder="请输入密码"
                  required
                  autoComplete={
                    mode === "login" ? "current-password" : "new-password"
                  }
                  {...register("password")}
                />
              </label>
            )}
            {error && <p role="alert">{error}</p>}
            {msg && <p>{msg}</p>}
            <Button disabled={isSubmitting}>
              {mode === "login"
                ? "登录"
                : mode === "finish"
                  ? "保存密码"
                  : "发送验证邮件"}
              <ArrowRight />
            </Button>
          </form>
          {mode !== "login" ? (
            <button onClick={() => go("login")}>返回登录</button>
          ) : (
            site?.registration && (
              <button onClick={() => go("register")}>注册新账号</button>
            )
          )}
        </div>
      </section>
    </main>
  );
}
function App() {
  const { data: site } = useData("/api/site"),
    me = useData("me");
  const [theme, setTheme] = useState(localStorage.theme || "auto"),
    [toggle, set] = useState(false);
  const loc = useLocation(),
    navigate = useNavigate();
  useEffect(() => {
    const q = matchMedia("(prefers-color-scheme: dark)");
    function apply() {
      document.documentElement.classList.toggle(
        "dark",
        theme === "dark" || (theme === "auto" && q.matches),
      );
    }
    apply();
    q.addEventListener("change", apply);
    localStorage.theme = theme;
    return () => q.removeEventListener("change", apply);
  }, [theme]);
  useEffect(() => {
    if (innerWidth < 850) set(false);
    window.scrollTo(0, 0);
  }, [loc.pathname]);
  if (me.isLoading)
    return (
      <div className="empty">
        <Mark />
      </div>
    );
  const u = me.data;
  if (!u) return <Login site={site} />;
  const groups = u.Admin ? nav : nav.slice(0, 2);
  const page = loc.pathname.slice(1) || "home",
    item = groups
      .flatMap((g) => g.slice(1))
      .concat([["account", "账号设置", UserRound]])
      .find((x) => x[0] === page);
  const Theme = theme === "auto" ? Monitor : theme === "dark" ? Moon : Sun;
  return (
    <div className={"shell " + (toggle ? "toggle" : "")}>
      <div className="shade" onClick={() => set(false)} />
      <aside>
        <Brand site={site} />
        <nav>
          {groups.map(([title, ...links]) => (
            <div key={title}>
              <small>{title}</small>
              {links.map(([id, label, Icon]) => (
                <Link
                  className={page === id ? "active" : ""}
                  key={id}
                  to={"/" + id}
                >
                  <Icon size={17} />
                  {label}
                </Link>
              ))}
            </div>
          ))}
        </nav>
        <Link className="profile" to="/account">
          <b>{u.Email[0].toUpperCase()}</b>
          <div>
            <strong>{u.Email}</strong>
            <small>{u.Admin ? "管理员" : "个人账号"}</small>
          </div>
          <ChevronRight size={15} />
        </Link>
      </aside>
      <main>
        <header>
          <Button
            size="icon"
            variant="ghost"
            aria-label="切换导航"
            onClick={() => set(!toggle)}
          >
            <PanelLeft />
          </Button>
          <span>控制台</span>
          <ChevronRight size={14} />
          {item?.[1]}
          <div className="grow" />
          <Button
            size="icon"
            variant="ghost"
            title={
              "主题 · " +
              { auto: "跟随系统", dark: "深色", light: "浅色" }[theme]
            }
            onClick={() =>
              setTheme({ auto: "light", light: "dark", dark: "auto" }[theme])
            }
          >
            <Theme />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            title="退出登录"
            onClick={async () => {
              await api("/api/auth/logout", {});
              location.replace("/");
            }}
          >
            <LogOut />
          </Button>
        </header>
        <div className="workspace" key={page}>
          <div className="row heading">
            <h1>{item?.[1] || "页面不存在"}</h1>
            {page === "home" && (
              <Button onClick={() => navigate("/debug")}>
                <Send />
                在线调试
              </Button>
            )}
          </div>
          {!item ? (
            <Link to="/">回到工作台</Link>
          ) : page === "home" || page === "stats" ? (
            <Dashboard global={page === "stats"} />
          ) : ["channels", "credentials", "keys"].includes(page) ? (
            <Resources kind={page} rate={site?.rate} />
          ) : page === "plugins" ? (
            <Plugins />
          ) : page === "debug" ? (
            <Debug />
          ) : page === "messages" || page === "monitor" ? (
            <History global={page === "monitor"} />
          ) : page === "docs" ? (
            <Suspense fallback="正在加载文档…">
              <Docs />
            </Suspense>
          ) : page === "account" ? (
            <div className="panel narrow">
              <h3>{u.Email}</h3>
              <Form
                label="保存并退出其他会话"
                submit={async (f) => {
                  const result = await api("account", Object.fromEntries(f));
                  if (result.sent) {
                    alert("验证码已发送到新邮箱，填写后再次保存。");
                    return;
                  }
                  alert("已保存");
                  location.reload();
                }}
              >
                <Field name="Password" title="当前密码" type="password" />
                <Field
                  name="Email"
                  title="更换邮箱"
                  type="email"
                  optional
                  description="填写新邮箱并保存以获取验证码，需已配置 SMTP。"
                />
                <Field name="Code" title="新邮箱验证码" optional />
                <Field
                  name="New"
                  title="新密码"
                  type="password"
                  optional
                  minLength={10}
                />
              </Form>
            </div>
          ) : (
            <Admin kind={page} />
          )}
        </div>
      </main>
    </div>
  );
}
createRoot(document.getElementById("root")!).render(
  <QueryClientProvider client={client}>
    <BrowserRouter>
      <App />
    </BrowserRouter>
  </QueryClientProvider>,
);
