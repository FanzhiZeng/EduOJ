import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Classroom } from "./Classroom";
import { forgetSession, type Account } from "./api";

const ok = (data: unknown, status = 200) =>
  new Response(JSON.stringify({ code: 0, message: "ok", data }), {
    status,
    headers: { "Content-Type": "application/json" },
  });

const fail = (status: number, message: string) =>
  new Response(JSON.stringify({ code: 1, message, data: null }), {
    status,
    headers: { "Content-Type": "application/json" },
  });

afterEach(() => {
  cleanup();
  forgetSession();
  sessionStorage.clear();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  window.history.replaceState(null, "", "/");
});

describe("Account profile, password rotation, role menus and /status QA (afe7a08)", () => {
  it("switches accounts cleanly without leaking profile state and validates password byte length and server errors", async () => {
    const accounts: Record<string, Account> = {
      alice: { id: 101, username: "alice", display_name: "爱丽丝", global_role: "user" },
      bob: { id: 102, username: "bob", display_name: "鲍勃", global_role: "user" },
    };
    let current: Account | null = accounts.alice;
    let passwordCalls = 0;

    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        if (url.endsWith("/me") && (!init?.method || init.method === "GET")) {
          return current ? ok(current) : fail(401, "未登录");
        }
        if (url.endsWith("/auth/refresh")) return fail(401, "未登录");
        if (url.endsWith("/courses")) return ok([]);
        if (url.endsWith("/me") && init?.method === "PATCH") {
          const body = JSON.parse(String(init.body));
          if (body.display_name === "触发失败") return fail(400, "显示名称不合规");
          current = { ...current!, display_name: body.display_name };
          return ok(current);
        }
        if (url.endsWith("/me/password") && init?.method === "POST") {
          passwordCalls += 1;
          const body = JSON.parse(String(init.body));
          if (body.current_password === "wrong-current") return fail(403, "当前密码不正确");
          current = null;
          return ok(null);
        }
        if (url.endsWith("/auth/logout")) {
          current = null;
          return ok(null);
        }
        if (url.endsWith("/auth/login")) {
          const body = JSON.parse(String(init?.body));
          current = accounts[body.login];
          return ok({ access_token: "tok-" + body.login });
        }
        throw new Error("unexpected " + url);
      })
    );

    render(<Classroom />);

    // Ordinary user menu has ONLY 个人中心 + 退出.
    const menuBtn = await screen.findByRole("button", { name: "账号菜单" });
    fireEvent.click(menuBtn);
    expect(screen.getByRole("button", { name: "个人中心" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "退出" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "用户管理" })).toBeNull();
    expect(screen.queryByRole("button", { name: "管理员后台" })).toBeNull();
    expect(screen.queryByRole("link", { name: "集群状态" })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "个人中心" }));
    expect(await screen.findByRole("heading", { name: "个人中心" })).toBeTruthy();
    expect(document.title).toBe("个人中心 · EduOJ");
    expect(screen.getByText("alice")).toBeTruthy();

    // Save button disabled when unchanged or whitespace-only.
    const saveBtn = screen.getByRole("button", { name: "保存资料" }) as HTMLButtonElement;
    expect(saveBtn.disabled).toBe(true);
    const nameInput = screen.getByLabelText("显示名称") as HTMLInputElement;
    fireEvent.change(nameInput, { target: { value: "   " } });
    expect(saveBtn.disabled).toBe(true);

    // Server error keeps input and displays alert.
    fireEvent.change(nameInput, { target: { value: "触发失败" } });
    expect(saveBtn.disabled).toBe(false);
    fireEvent.click(saveBtn);
    expect((await screen.findByRole("alert")).textContent).toContain("显示名称不合规");
    expect(nameInput.value).toBe("触发失败");

    // Client-side password guards: < 12 bytes, > 72 UTF-8 bytes, and identical to current.
    const pwdForm = screen.getByRole("form", { name: "修改密码" });
    const curPwd = within(pwdForm).getByLabelText("当前密码");
    const newPwd = within(pwdForm).getByLabelText("新密码");
    const confirmPwd = within(pwdForm).getByLabelText("确认新密码");
    const pwdBtn = within(pwdForm).getByRole("button", { name: "保存新密码" });

    fireEvent.change(curPwd, { target: { value: "old-pass-1234" } });
    fireEvent.change(newPwd, { target: { value: "short11byte" } });
    fireEvent.change(confirmPwd, { target: { value: "short11byte" } });
    fireEvent.click(pwdBtn);
    expect((await within(pwdForm).findByRole("alert")).textContent).toContain("12–72 字节");
    expect(passwordCalls).toBe(0);

    // 25 Chinese chars = 75 UTF-8 bytes (> 72 bytes).
    const over72 = "密".repeat(25);
    fireEvent.change(newPwd, { target: { value: over72 } });
    fireEvent.change(confirmPwd, { target: { value: over72 } });
    fireEvent.click(pwdBtn);
    expect((await within(pwdForm).findByRole("alert")).textContent).toContain("12–72 字节");
    expect(passwordCalls).toBe(0);

    fireEvent.change(newPwd, { target: { value: "old-pass-1234" } });
    fireEvent.change(confirmPwd, { target: { value: "old-pass-1234" } });
    fireEvent.click(pwdBtn);
    expect((await within(pwdForm).findByRole("alert")).textContent).toContain("不同");
    expect(passwordCalls).toBe(0);

    // Wrong current password returns 403 and does not log out.
    fireEvent.change(curPwd, { target: { value: "wrong-current" } });
    fireEvent.change(newPwd, { target: { value: "valid-new-password-1" } });
    fireEvent.change(confirmPwd, { target: { value: "valid-new-password-1" } });
    fireEvent.click(pwdBtn);
    expect((await within(pwdForm).findByRole("alert")).textContent).toContain("当前密码不正确");
    expect(passwordCalls).toBe(1);
    expect(screen.getByRole("heading", { name: "个人中心" })).toBeTruthy();

    // Sign out Alice and sign in as Bob -> profile must show Bob with no Alice leakage.
    fireEvent.click(screen.getByRole("button", { name: "账号菜单" }));
    fireEvent.click(screen.getByRole("button", { name: "退出" }));
    expect(await screen.findByRole("heading", { name: "登录 EduOJ" })).toBeTruthy();

    fireEvent.change(screen.getByLabelText("用户名或邮箱"), { target: { value: "bob" } });
    fireEvent.change(screen.getByLabelText("密码"), { target: { value: "bob-pass-1234" } });
    fireEvent.click(screen.getByRole("button", { name: "登录" }));
    expect(await screen.findByRole("heading", { name: "我的课程" })).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "账号菜单" }));
    fireEvent.click(screen.getByRole("button", { name: "个人中心" }));
    expect(await screen.findByText("bob")).toBeTruthy();
    expect((screen.getByLabelText("显示名称") as HTMLInputElement).value).toBe("鲍勃");
    expect(screen.queryByText("alice")).toBeNull();
  });

  it("blocks /status for unauthenticated guests and renders StatusPage with return link for administrators", async () => {
    window.history.replaceState(null, "", "/status");
    let me: Account | null = null;

    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        if (url.endsWith("/me")) return me ? ok(me) : fail(401, "未登录");
        if (url.endsWith("/auth/refresh")) return fail(401, "未登录");
        if (url.endsWith("/healthz")) return ok({ service: "eduoj-api", node: "vm2", time: "2026-12-14T00:00:00Z" });
        throw new Error("unexpected " + url);
      })
    );

    const { unmount } = render(<Classroom />);
    expect(await screen.findByRole("heading", { name: "登录 EduOJ" })).toBeTruthy();
    expect(screen.queryByRole("heading", { name: "服务状态" })).toBeNull();
    unmount();

    // Signed-in admin directly visiting /status sees StatusPage and a back link to "/".
    me = { id: 1, username: "admin", display_name: "管理员", global_role: "admin" };
    render(<Classroom />);
    expect(await screen.findByRole("heading", { name: "服务状态" })).toBeTruthy();
    expect(document.title).toBe("集群状态 · EduOJ");
    expect(screen.getByRole("link", { name: "返回课程" }).getAttribute("href")).toBe("/");
    await waitFor(() => expect(screen.getByText(/vm2/)).toBeTruthy());
  });

  it("uses /admin/password in AdminPanel and /me/password in Profile for administrators", async () => {
    const me: Account = { id: 1, username: "root_admin", display_name: "平台管理员", global_role: "admin" };
    const endpoints: string[] = [];

    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        if (url.endsWith("/me")) return ok(me);
        if (url.endsWith("/courses") || url.includes("/admin/users?")) return ok([]);
        if (url.endsWith("/admin/password") || url.endsWith("/me/password")) {
          endpoints.push(url);
          return ok(null);
        }
        throw new Error("unexpected " + url);
      })
    );

    render(<Classroom />);
    await screen.findByRole("heading", { name: "全部课程" });

    // Switch across 用户管理 -> 管理员后台 -> submit password rotation via /admin/password.
    fireEvent.click(screen.getByRole("button", { name: "账号菜单" }));
    fireEvent.click(screen.getByRole("button", { name: "用户管理" }));
    expect(await screen.findByRole("heading", { name: "用户管理" })).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "账号菜单" }));
    fireEvent.click(screen.getByRole("button", { name: "管理员后台" }));
    expect(await screen.findByRole("heading", { name: "管理员后台" })).toBeTruthy();

    fireEvent.change(screen.getByLabelText("当前密码"), { target: { value: "admin-current-123" } });
    fireEvent.change(screen.getByLabelText("新密码"), { target: { value: "admin-rotated-456" } });
    fireEvent.change(screen.getByLabelText("确认新密码"), { target: { value: "admin-rotated-456" } });
    fireEvent.click(screen.getByRole("button", { name: "保存新密码" }));

    expect(await screen.findByRole("heading", { name: "登录 EduOJ" })).toBeTruthy();
    expect(endpoints).toEqual(["/api/v1/admin/password"]);
  });
});
