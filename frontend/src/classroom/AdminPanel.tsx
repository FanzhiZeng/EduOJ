import { useState, type FormEvent } from "react";
import { CreateCourse, UserManagement } from "./Management";
import { api, explain } from "./api";

export function AdminPanel({ signedOut }: { signedOut: () => void }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function change(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const fields = new FormData(form);
    if (fields.get("new_password") !== fields.get("confirm")) {
      setError("两次输入的新密码不一致。");
      return;
    }
    setBusy(true);
    setError("");
    try {
      await api("/admin/password", "POST", {
        current_password: fields.get("current_password"), new_password: fields.get("new_password"),
      });
      form.reset();
      signedOut();
    } catch (e) { setError(explain(e)); } finally { setBusy(false); }
  }
  return <main><h1>管理员后台</h1><CreateCourse/><UserManagement/><section className="panel"><h2 id="password-heading">修改管理员密码</h2>
    <form method="post" aria-labelledby="password-heading" onSubmit={change}>
      <label htmlFor="admin-current">当前密码</label>
      <input required id="admin-current" name="current_password" type="password" autoComplete="current-password"/>
      <label htmlFor="admin-new">新密码</label>
      <input required minLength={12} id="admin-new" name="new_password" type="password" autoComplete="new-password" aria-describedby="admin-password-hint"/>
      <small id="admin-password-hint">12–72 字节。修改后，所有设备都需要用新密码重新登录。</small>
      <label htmlFor="admin-confirm">确认新密码</label>
      <input required id="admin-confirm" name="confirm" type="password" autoComplete="new-password"/>
      {error && <p role="alert">{error}</p>}
      <button disabled={busy}>{busy ? "正在保存…" : "保存新密码"}</button>
    </form></section></main>;
}
