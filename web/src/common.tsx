import { useState } from "react";
import { QueryClient, useQuery } from "@tanstack/react-query";
import { Dialog, DialogContent, DialogTitle } from "./components/ui/dialog";
import { Input } from "./components/ui/input";
import { Button } from "./components/ui/button";
import { Copy, Inbox, Check } from "lucide-react";
export { Input, Button };
export const client = new QueryClient({
  defaultOptions: { queries: { retry: false, staleTime: 5000 } },
});
export const admin = "/api/admin/v1/",
  base = "/api/console/v1/";
export async function api(path: string, body?: any, method?: string) {
  const form = body instanceof FormData;
  const res = await fetch(path.startsWith("/") ? path : base + path, {
    method: method || (body ? "POST" : "GET"),
    headers: form ? {} : { "Content-Type": "application/json" },
    body: form ? body : JSON.stringify(body),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    if (res.status === 401 && !path.includes("/auth/") && path !== "me")
      client.setQueryData(["me"], null);
    throw Error(data.error || "请求失败，请稍后重试");
  }
  return data;
}
export function useData(path: string, poll = false) {
  return useQuery({
    queryKey: [path],
    queryFn: () => api(path),
    enabled: !!path,
    refetchInterval: poll ? 6000 : false,
  });
}
export function Modal({ title, children, close }: any) {
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) close();
      }}
    >
      <DialogContent
        aria-describedby={undefined}
        className="max-h-[90vh] overflow-y-auto"
      >
        <DialogTitle>{title}</DialogTitle>
        {children}
      </DialogContent>
    </Dialog>
  );
}
export function Form({ submit, label = "保存", children }: any) {
  const [err, error] = useState(""),
    [busy, set] = useState(false);
  return (
    <form
      onSubmit={async (e) => {
        e.preventDefault();
        set(true);
        error("");
        try {
          await submit(
            new FormData(e.currentTarget),
            (e.nativeEvent as SubmitEvent).submitter,
          );
        } catch (e: any) {
          error(e.message);
        } finally {
          set(false);
        }
      }}
    >
      {children}
      {err && <p role="alert">{err}</p>}
      <Button disabled={busy}>{busy ? "处理中…" : label}</Button>
    </form>
  );
}
export function Field({
  title,
  name,
  type = "text",
  value,
  options,
  optional,
  description,
  ...props
}: any) {
  return (
    <label>
      {title}
      {optional && <small>（选填）</small>}
      {options ? (
        <select name={name} required={!optional} defaultValue={value}>
          {options.map((x) => (
            <option key={x.value ?? x} value={x.value ?? x}>
              {x.name ?? x}
            </option>
          ))}
        </select>
      ) : (
        <Input
          name={name}
          defaultValue={value}
          type={type}
          required={!optional}
          {...props}
        />
      )}
      {description && <small>{description}</small>}
    </label>
  );
}
export const fields = (cfg: any, prefix = "", vals: any = {}) =>
  Object.entries(cfg || {}).map(([k, v]: any) => (
    <Field key={k} {...v} name={prefix + k} value={vals?.[k]} />
  ));
export function extract(f: FormData, prefix = "") {
  return Object.fromEntries(
    [...f]
      .filter(([k]) => k.startsWith(prefix))
      .map(([k, v]) => [k.slice(prefix.length), v]),
  );
}
export function Empty({ title = "暂无记录", children }: any) {
  return (
    <div className="empty">
      <Inbox size={32} strokeWidth={1.5} />
      <strong>{title}</strong>
      {children}
    </div>
  );
}
export function Table({ heads, rows, empty }: any) {
  return rows.length ? (
    <div className="scroll">
      <table>
        <thead>
          <tr>
            {heads.map((h) => (
              <th key={h}>{h}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((r, i) => (
            <tr key={i}>
              {r.map((cell, j) => (
                <td key={j}>{cell}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  ) : (
    empty || <Empty />
  );
}
export const status = {
  success: "成功",
  processing: "投递中",
  queued: "排队中",
  paused: "已暂停",
  partial_success: "部分成功",
  failed: "失败",
  expired: "已过期",
  retrying: "重试中",
};
export function Badge({ value }: any) {
  return (
    <span className={"badge " + value}>
      {typeof value === "boolean"
        ? value
          ? "已启用"
          : "已停用"
        : status[value] || value}
    </span>
  );
}
export const date = (d) =>
  new Date(d).toLocaleString("zh-CN", { hour12: false });
export function Code({ text }: any) {
  const [done, set] = useState(false);
  return (
    <div className="code">
      <pre>{text}</pre>
      <Button
        variant="ghost"
        size="icon"
        aria-label="复制"
        onClick={async () => {
          await navigator.clipboard.writeText(text);
          set(true);
          setTimeout(() => set(false), 1500);
        }}
      >
        {done ? <Check /> : <Copy />}
      </Button>
    </div>
  );
}
export function Mark() {
  return (
    <svg width="34" height="34" viewBox="0 0 36 36" fill="none">
      <rect width="36" height="36" rx="10" fill="#235FFC" />
      <path d="M7 16 29 7 20 29l-3-10-10-3Z" fill="white" />
      <path d="m17 19 12-12-9 22Z" fill="#B9D7FF" />
    </svg>
  );
}
