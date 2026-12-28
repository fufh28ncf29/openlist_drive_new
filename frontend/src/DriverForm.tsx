import { useState } from "react";
import { write } from "./api";
import { field, refresh, useWork, WorkForm } from "./workspace";

type Field = {
  name: string;
  type: string;
  required: boolean;
  default: string;
  options: string;
};
export type Driver = {
  name: string;
  writable: boolean;
  restorable: boolean;
  additional?: Field[] | null;
};
const labels: Record<string,string> = {
  root_folder_path:"根目录路径", root_folder_id:"根目录 ID", remote_path:"密文所在的源目录",
  username:"用户名", password:"密码", salt:"盐值（第二密码）", token:"令牌",
  filename_encryption:"文件名加密方式", directory_name_encryption:"加密目录名",
  encrypted_suffix:"密文后缀", filename_encoding:"文件名编码", thumbnail:"预生成缩略图",
  show_hidden:"显示隐藏文件", refresh_token:"刷新令牌", cookie:"Cookie",
  client_id:"客户端 ID", client_secret:"客户端密钥", use_online_api:"使用在线 API",
  api_url_address:"令牌刷新地址", redirect_uri:"重定向地址", url:"服务地址",
  meta_password:"元信息密码", order_by:"排序方式", order_direction:"排序方向",
  address:"服务地址", vendor:"服务商", region:"区域", bucket:"存储桶",
  endpoint:"服务端点", access_key_id:"访问密钥 ID", secret_access_key:"访问密钥",
  page_size:"每页数量", chunk_size:"分片大小", drive_type:"云盘类型",
};
const numeric = (f: Field) => /^(number|u?int\d*|float\d*)$/.test(f.type);
function Input({ f }: { f: Field }) {
  const name = "option-" + f.name;
  const title = labels[f.name] || f.name;
  const secret = /password|secret|token|cookie|salt|authorization|key|session/i.test(f.name);
  if (f.type === "bool") return (
    <label style={{display:"flex", alignItems:"center"}}>
      <input style={{width:20,height:20}} name={name} type="checkbox" defaultChecked={f.default === "true"} />
      {title}
    </label>
  );
  const choices = f.options?.split(",").filter(Boolean) || [];
  return <label>{title}{f.required && " *"}
    {choices.length ? (
      <select name={name} required={f.required} defaultValue={f.default}>
        {!choices.includes(f.default) && <option value={f.default}>{f.default || "请选择"}</option>}
        {choices.map((v) => <option key={v} value={v}>{v}</option>)}
      </select>
    ) : (
      <input name={name} type={secret ? "password" : numeric(f) ? "number" : "text"}
        autoComplete={secret ? "new-password" : "off"} required={f.required}
        defaultValue={f.default} step={numeric(f) ? "any" : undefined} />
    )}
  </label>;
}

export function DriverForm({ drivers, back, lock }: {
  drivers: Driver[];
  back: () => void;
  lock: (v: boolean) => void;
}) {
  const w = useWork();
  const [name, choose] = useState(drivers.find((d) => d.name === "Crypt")?.name || drivers[0]?.name);
  const fields = drivers.find((d) => d.name === name)?.additional?.filter((f) => !f.name.includes("insecure")) || [];
  function save(d: FormData) {
    void w.run(async () => {
      const opts: Record<string,unknown> = {};
      for (const f of fields) {
        const key = "option-" + f.name;
        const value = String(d.get(key) ?? "");
        opts[f.name] = f.type === "bool" ? d.has(key) : numeric(f) ? Number(value) : value;
      }
      lock(true);
      try {
        const result = await write<{status: string}>("/sites/local/restore", {
          driver: name, mount_path: field(d, "mount"), addition: JSON.stringify(opts), cache_expiration: 30,
        });
        if (result.status !== "loaded") throw Error("配置已保存，驱动未加载。请返回列表检查挂载和授权。");
        back();
      } finally {
        refresh("pages", "files", "resource", "search");
        lock(false);
      }
    });
  }
  return <>
    <button className="btn" disabled={w.busy} onClick={back}>返回存储列表</button>
    <WorkForm busy={w.busy} label="添加到本机" save={save}>
      <label>存储驱动
        <select value={name} disabled={w.busy} onChange={(e) => choose(e.target.value)}>
          {drivers.map((d) => <option key={d.name}>{d.name}</option>)}
        </select>
      </label>
      <label>挂载路径<input name="mount" required placeholder="/家庭相册" pattern="/.*" /></label>
      {name === "Crypt" && <small>请先挂载密文所在的网盘。读取已有加密目录时，密码、盐值和文件名规则须与原配置一致。</small>}
      {fields.map((f) => <Input key={name + ":" + f.name} f={f} />)}
      <small>请核对服务和令牌刷新地址。连接凭据会保存到本机 OpenList，部分驱动需要在服务商处另行授权。</small>
      {w.status}
    </WorkForm>
  </>;
}
