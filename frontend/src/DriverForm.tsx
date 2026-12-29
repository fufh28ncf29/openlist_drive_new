import { useState } from "react";
import { write } from "./api";
import { field, refresh, useWork, WorkForm } from "./workspace";

type Field = {
  name: string;
  type: string;
  required: boolean;
  default: string;
  options: string;
  help?: string;
};
export type DriverGuide = {
  category: string;
  authMode: string;
  summary: string;
  steps: string[];
};
export type Driver = {
  name: string;
  writable: boolean;
  restorable: boolean;
  supported?: boolean;
  reasonCode?: string;
  unsupportedReason?: string;
  guide?: DriverGuide;
  common?: Field[] | null;
  additional?: Field[] | null;
};
const authModeLabels: Record<string, string> = {
  credentials: "账号与专用密码",
  local_source: "本机已有源挂载",
  access_key: "访问密钥 (Access Key)",
  oauth_token: "OAuth 刷新令牌",
  cookie: "网页会话 Cookie / 令牌",
  share_link: "公开或加密分享链接",
  disabled: "客户端托管",
};
const labels: Record<string, string> = {
  root_folder_path: "根目录路径", root_folder_id: "根目录 ID", remote_path: "源挂载路径",
  paths: "聚合源路径列表（每行一项）",
  username: "用户名", password: "密码", salt: "盐值（第二密码）", token: "令牌",
  filename_encryption: "文件名加密方式", directory_name_encryption: "加密目录名",
  encrypted_suffix: "密文后缀", filename_encoding: "文件名编码", thumbnail: "预生成缩略图",
  show_hidden: "显示隐藏文件", refresh_token: "刷新令牌", cookie: "Cookie",
  client_id: "客户端 ID", client_secret: "客户端密钥", use_online_api: "使用在线 API",
  api_url_address: "令牌刷新地址", redirect_uri: "重定向地址", url: "服务地址",
  meta_password: "元信息密码", order_by: "排序方式", order_direction: "排序方向",
  address: "服务地址", vendor: "服务商", region: "区域", bucket: "存储桶",
  endpoint: "服务端点", access_key_id: "访问密钥 ID", secret_access_key: "访问密钥",
  page_size: "每页数量", chunk_size: "分片大小", drive_type: "云盘类型",
  share_id: "分享 ID", share_pwd: "提取码", host: "主机地址", port: "端口",
  share_name: "共享名称", private_key: "私钥",
};
const numeric = (f: Field) => /^(number|u?int\d*|float\d*)$/.test(f.type);
export function DriverGuideCard({ name, guide }: { name: string; guide: DriverGuide }) {
  return (
    <div className="work-block admin-guide">
      <div className="work-row">
        <strong>{name} 授权与配置向导</strong>
        <small>{authModeLabels[guide.authMode] || guide.authMode}</small>
      </div>
      <p>{guide.summary}</p>
      <ol className="guide-steps">
        {guide.steps.map((step, i) => (
          <li key={i}>{step}</li>
        ))}
      </ol>
    </div>
  );
}
function Input({ f, driver }: { f: Field; driver?: string }) {
  const name = "option-" + f.name;
  const title =
    driver === "Crypt" && f.name === "remote_path"
      ? "密文所在的源目录"
      : labels[f.name] || f.name;
  const secret = /password|secret|token|cookie|salt|authorization|key|session/i.test(f.name);
  if (f.type === "bool") {
    return (
      <div className="field-group">
        <label className="check">
          <input name={name} type="checkbox" defaultChecked={f.default === "true"} />
          {title}
        </label>
        {f.help && <small>{f.help}</small>}
      </div>
    );
  }
  const choices = f.options?.split(",").filter(Boolean) || [];
  return (
    <div className="field-group">
      <label>
        {title}
        {f.required && " *"}
        {choices.length ? (
          <select name={name} required={f.required} defaultValue={f.default}>
            {!choices.includes(f.default) && <option value={f.default}>{f.default || "请选择"}</option>}
            {choices.map((v) => (
              <option key={v} value={v}>
                {v}
              </option>
            ))}
          </select>
        ) : f.type === "text" && !secret ? (
          <textarea name={name} rows={3} required={f.required} defaultValue={f.default} />
        ) : (
          <input
            name={name}
            type={secret ? "password" : numeric(f) ? "number" : "text"}
            autoComplete={secret ? "new-password" : "off"}
            required={f.required}
            defaultValue={f.default}
            step={numeric(f) ? "any" : undefined}
          />
        )}
      </label>
      {f.help && <small>{f.help}</small>}
    </div>
  );
}

export function DriverForm({
  siteId = "local",
  drivers,
  back,
  lock,
  target,
}: {
  siteId?: string;
  target?: { id: string; rev: string; driver: string; mountPath: string } | undefined;
  drivers: Driver[];
  back: () => void;
  lock: (v: boolean) => void;
}) {
  const w = useWork();
  const [filter, setFilter] = useState("");
  const [allowLanHttp, setAllowLanHttp] = useState(false);
  const [name, choose] = useState(
    target?.driver || drivers.find((d) => d.name === "Crypt")?.name || drivers[0]?.name || "",
  );
  const filtered = target
    ? drivers
    : drivers.filter((d) => !filter.trim() || d.name.toLowerCase().includes(filter.trim().toLowerCase()));
  const activeName = filtered.some((d) => d.name === name) ? name : filtered[0]?.name || name;
  const current = drivers.find((d) => d.name === activeName);
  const fields = (current?.additional || []).filter((f) => allowLanHttp || !f.name.includes("insecure"));
  const supportsLanToggle = activeName === "WebDav" || activeName === "OpenList" || activeName === "AList V3";

  function save(d: FormData) {
    void w.run(async () => {
      const opts: Record<string, unknown> = {};
      for (const f of fields) {
        const key = "option-" + f.name;
        const value = String(d.get(key) ?? "");
        opts[f.name] = f.type === "bool" ? d.has(key) : numeric(f) ? Number(value) : value;
      }
      lock(true);
      try {
        const endpoint = target
          ? `/sites/${siteId}/storages/${target.id}`
          : `/sites/${siteId}/restore`;
        const result = await write<{ status: string }>(
          endpoint,
          {
            driver: activeName,
            mount_path: field(d, "mount"),
            addition: JSON.stringify(opts),
            cache_expiration: 30,
            allowLanHttp: supportsLanToggle && allowLanHttp,
          },
          target ? "PUT" : "POST",
          target?.rev,
        );
        if (result.status !== "loaded") {
          throw Error("配置已保存，驱动未加载。请返回列表检查挂载和授权。");
        }
        back();
      } finally {
        refresh("pages", "files", "resource", "search");
        lock(false);
      }
    });
  }

  return (
    <>
      <button className="btn" disabled={w.busy} onClick={back}>
        返回存储列表
      </button>
      {target && (
        <p>
          请重新填写全部连接参数和凭据。保存时会替换此挂载的驱动配置，原密码和令牌不会回填。请先保留原备份。
        </p>
      )}
      {!target && drivers.length > 12 && (
        <label>
          筛选驱动（共 {drivers.length} 个可用）
          <input
            type="search"
            value={filter}
            disabled={w.busy}
            placeholder="输入关键字，如 Quark / 115 / SMB / Alias / SFTP"
            onChange={(e) => setFilter(e.target.value)}
          />
        </label>
      )}
      {current?.guide && <DriverGuideCard name={current.name} guide={current.guide} />}
      <WorkForm busy={w.busy} label={target ? "替换驱动配置" : siteId === "local" ? "添加到本机" : "添加到远端站点"} save={save}>
        <label>
          存储驱动
          <select
            value={activeName}
            disabled={w.busy || !!target}
            onChange={(e) => choose(e.target.value)}
          >
            {filtered.map((d) => (
              <option key={d.name}>{d.name}</option>
            ))}
          </select>
        </label>
        <label>
          挂载路径
          <input
            name="mount"
            defaultValue={target?.mountPath}
            readOnly={!!target}
            required
            placeholder="/家庭相册"
            pattern="/.*"
          />
        </label>
        {supportsLanToggle && (
          <label className="check">
            <input
              type="checkbox"
              checked={allowLanHttp}
              disabled={w.busy}
              onChange={(e) => setAllowLanHttp(e.target.checked)}
            />
            允许局域网内网 HTTP 或自签证书（仅限内网 NAS）
          </label>
        )}
        {activeName === "Crypt" && (
          <small>请先挂载密文所在的网盘。读取已有加密目录时，密码、盐值和文件名规则须与原配置一致。</small>
        )}
        {fields.map((f) => (
          <Input key={activeName + ":" + f.name} f={f} driver={activeName} />
        ))}
        <small>请核对服务和令牌刷新地址。连接凭据会保存到目标 OpenList 实例，部分驱动需要在服务商处另行授权。</small>
        {w.status}
      </WorkForm>
    </>
  );
}
