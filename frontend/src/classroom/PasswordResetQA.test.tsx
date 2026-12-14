import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { UserManagement } from "./Management";
import { Classroom } from "./Classroom";
import { forgetSession } from "./api";

afterEach(() => {
  cleanup();
  forgetSession();
  localStorage.clear();
  sessionStorage.clear();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  window.history.replaceState(null, "", "/");
});

const ok = (data: unknown) =>
  new Response(JSON.stringify({ code: 0, message: "ok", data }), {
    status: 200,
    headers: { "Content-Type": "application/json" },
  });

const errResp = (status: number, message: string) =>
  new Response(JSON.stringify({ code: 1, message, data: null }), {
    status,
    headers: { "Content-Type": "application/json" },
  });

const admin = {
  id: 1,
  username: "eduoj_admin",
  display_name: "平台管理员",
  global_role: "admin",
  is_active: true,
  password_version: 2,
};

describe("Password reset and forced rotation QA (eb242e8)", () => {
  it("protects in-flight reset from Esc cancel, handles 5xx/409 refresh, and never persists temporary secrets", async () => {
    HTMLDialogElement.prototype.showModal ??= function () {
      this.open = true;
    };
    HTMLDialogElement.prototype.close ??= function () {
      this.open = false;
    };

    let listVersion = 9;
    let resolveInFlight: ((r: Response) => void) | undefined;
    let resetAttempt = 0;
    const sentPayloads: Array<{ path: string; body: Record<string, unknown> }> = [];

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: string, init?: RequestInit) => {
        const method = init?.method ?? "GET";
        if (method === "GET" && input.startsWith("/api/v1/admin/users")) {
          return ok({page:1,page_size:20,total:4,items:[
            admin,
            {
              id: 2,
              username: "second_admin",
              display_name: "副管理员",
              global_role: "admin",
              is_active: true,
              password_version: 1,
            },
            {
              id: 7,
              username: "stu_reset",
              display_name: "重置学生",
              global_role: "user",
              is_active: true,
              password_version: listVersion,
            },
            {
              id: 8,
              username: "stu_disabled",
              display_name: "停用学生",
              global_role: "user",
              is_active: false,
              password_version: 3,
            },
          ]});
        }
        if (method === "POST" && input === "/api/v1/admin/users/7/reset-password") {
          resetAttempt++;
          sentPayloads.push({
            path: input,
            body: JSON.parse(String(init?.body ?? "{}")),
          });
          if (resetAttempt === 1) {
            return await new Promise<Response>((resolve) => {
              resolveInFlight = resolve;
            });
          }
          if (resetAttempt === 2) {
            listVersion = 10;
            return errResp(409, "账号不可重置或状态已变更，请刷新用户列表");
          }
          return ok({ temporary_password: "qa-temp-secret-32-chars-fixture!" });
        }
        throw new Error(`Unexpected fetch: ${method} ${input}`);
      }),
    );

    render(<UserManagement />);
    const resetButtons = await screen.findAllByRole("button", { name: "重置密码" });
    // Only the single active non-admin user gets a reset button (not admins or disabled users).
    expect(resetButtons).toHaveLength(1);

    fireEvent.click(resetButtons[0]);
    const dialog = document.querySelector("dialog.reset-dialog") as HTMLDialogElement;
    expect(dialog).toBeTruthy();

    // 1. In-flight 503: Esc cancel is blocked while busy, password input is cleared, and ambiguous 5xx copy is shown.
    fireEvent.change(screen.getByLabelText("你的管理员密码"), { target: { value: "operator-secret-1" } });
    fireEvent.click(screen.getByRole("button", { name: "确认重置" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "正在重置…" }).hasAttribute("disabled")).toBe(true));
    expect((screen.getByLabelText("你的管理员密码") as HTMLInputElement).value).toBe("");

    // Dispatching cancel while busy must NOT unmount the dialog.
    fireEvent(dialog, new Event("cancel", { cancelable: true }));
    expect(document.querySelector("dialog.reset-dialog")).toBeTruthy();

    resolveInFlight!(errResp(503, "internal error"));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("未能确认重置结果");

    // 2. 409 conflict: closing dialog refreshes user list so next open sends the updated password_version=10.
    fireEvent.change(screen.getByLabelText("你的管理员密码"), { target: { value: "operator-secret-2" } });
    fireEvent.click(screen.getByRole("button", { name: "确认重置" }));
    await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("请刷新用户列表"));

    fireEvent.click(screen.getByRole("button", { name: "取消" }));
    await waitFor(() => expect(document.querySelector("dialog.reset-dialog")).toBeNull());

    // Re-open after automatic refresh and confirm reset succeeds with password_version=10.
    fireEvent.click(await screen.findByRole("button", { name: "重置密码" }));
    fireEvent.change(screen.getByLabelText("你的管理员密码"), { target: { value: "operator-secret-3" } });
    fireEvent.click(screen.getByRole("button", { name: "确认重置" }));

    const receiptInput = (await screen.findByDisplayValue("qa-temp-secret-32-chars-fixture!")) as HTMLInputElement;
    expect(receiptInput.readOnly).toBe(true);
    fireEvent(document.querySelector("dialog.reset-dialog")!, new Event("cancel", { cancelable: true }));
    expect(screen.getByDisplayValue("qa-temp-secret-32-chars-fixture!")).toBe(receiptInput);
    expect(sentPayloads[0].body).toEqual({ current_password: "operator-secret-1", password_version: 9 });
    expect(sentPayloads[2].body).toEqual({ current_password: "operator-secret-3", password_version: 10 });

    // Temporary secret must never be persisted to browser storage.
    expect(JSON.stringify(localStorage)).not.toContain("qa-temp-secret-32-chars-fixture!");
    expect(JSON.stringify(sessionStorage)).not.toContain("qa-temp-secret-32-chars-fixture!");

    fireEvent.click(screen.getByRole("button", { name: "我已保存，关闭" }));
    await waitFor(() => expect(screen.queryByDisplayValue("qa-temp-secret-32-chars-fixture!")).toBeNull());
  });

  it("forces restricted admin through /me/password (not /admin/password), returns to login with notice, and supports sign-out", async () => {
    const calls: Array<{ method: string; path: string; body?: Record<string, unknown> }> = [];
    let loggedOut = false;

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: string, init?: RequestInit) => {
        const method = init?.method ?? "GET";
        const body = init?.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : undefined;
        calls.push({ method, path: input, body });
        if (input === "/api/v1/me") {
          return loggedOut ? errResp(401, "请登录") : ok({ ...admin, must_change_password: true });
        }
        if (input === "/api/v1/me/password" && method === "POST") {
          loggedOut = true;
          return ok(null);
        }
        if (input === "/api/v1/auth/logout" && method === "POST") {
          loggedOut = true;
          return ok(null);
        }
        throw new Error(`Unexpected restricted-session request: ${method} ${input}`);
      }),
    );

    const { unmount } = render(<Classroom />);
    await screen.findByRole("heading", { name: "设置新密码" });
    expect(document.title).toBe("设置新密码 · EduOJ");

    // Complete mandatory password change -> must call /me/password, not /admin/password.
    fireEvent.change(screen.getByLabelText("当前密码"), { target: { value: "temporary-secret-value" } });
    fireEvent.change(screen.getByLabelText("新密码"), { target: { value: "Brand-New-Admin-Pass-2026!" } });
    fireEvent.change(screen.getByLabelText("确认新密码"), { target: { value: "Brand-New-Admin-Pass-2026!" } });
    fireEvent.click(screen.getByRole("button", { name: "保存新密码" }));

    const notice = await screen.findByRole("status");
    expect(notice.textContent).toContain("密码已更新，请用新密码重新登录");
    expect(calls.some((c) => c.path === "/api/v1/me/password")).toBe(true);
    expect(calls.some((c) => c.path === "/api/v1/admin/password")).toBe(false);
    unmount();

    // Verify restricted user can also sign out cleanly without changing password yet.
    loggedOut = false;
    calls.length = 0;
    render(<Classroom />);
    await screen.findByRole("heading", { name: "设置新密码" });
    fireEvent.click(screen.getByRole("button", { name: "退出登录" }));
    await screen.findByRole("button", { name: "登录" });
    expect(calls.some((c) => c.path === "/api/v1/auth/logout" && c.method === "POST")).toBe(true);
  });
});
