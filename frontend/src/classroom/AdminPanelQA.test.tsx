import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { AdminPanel } from "./AdminPanel";
import { Classroom } from "./Classroom";
import { forgetSession } from "./api";

afterEach(() => {
  cleanup();
  forgetSession();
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
    status: 400 <= status ? status : 400,
    headers: { "Content-Type": "application/json" },
  });

const directoryPage = (items: unknown[], page = 1, page_size = 20, total = items.length) =>
  ok({ items, total, page, page_size });

describe("AdminPanel & P1 UserManagement QA (a22693c + 7b72aab)", () => {
  it("supports ArrowLeft/ArrowRight/Home/End roving tabs, keeps search and course drafts, and clears passwords on leave", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: string) => {
        if (input.startsWith("/api/v1/admin/audit?")) return errResp(503,"暂不可用");
        if (input.startsWith("/api/v1/admin/judge-queue?")) return errResp(503,"暂不可用");
        if (input.startsWith("/api/v1/admin/courses?")) return directoryPage([]);
        if (input.startsWith("/api/v1/admin/users")) {
          return directoryPage([
            {
              id: 1,
              username: "eduoj_admin",
              display_name: "平台管理员",
              global_role: "admin",
              is_active: true,
              password_version: 2,
              reset_status: "none",
            },
            {
              id: 5,
              username: "teacher_li",
              display_name: "李老师",
              global_role: "user",
              is_active: true,
              password_version: 1,
              reset_status: "none",
            },
          ]);
        }
        throw new Error(`Unexpected fetch: ${input}`);
      }),
    );

    const back = vi.fn();
    render(<AdminPanel openCourse={vi.fn()} signedOut={vi.fn()} back={back} />);

    const usersTab = screen.getByRole("tab", { name: "用户管理" });
    const createTab = screen.getByRole("tab", { name: "课程管理" });
    const passwordTab = screen.getByRole("tab", { name: "修改密码" });

    expect(usersTab.getAttribute("aria-selected")).toBe("true");
    expect(usersTab.tabIndex).toBe(0);
    expect(createTab.tabIndex).toBe(-1);
    expect(passwordTab.tabIndex).toBe(-1);
    await screen.findByText("李老师");

    const searchInput = screen.getByLabelText("搜索用户") as HTMLInputElement;
    fireEvent.change(searchInput, { target: { value: "李老师" } });

    usersTab.focus();
    fireEvent.keyDown(usersTab, { key: "ArrowRight" });
    expect(document.activeElement).toBe(createTab);
    expect(createTab.getAttribute("aria-selected")).toBe("true");

    fireEvent.click(screen.getByRole("button", { name: "创建课程" }));
    const titleInput = screen.getByLabelText("课程名称") as HTMLInputElement;
    const slugInput = screen.getByLabelText("课程标识") as HTMLInputElement;
    const teacherInput = screen.getByLabelText("首位教师的用户名或邮箱") as HTMLInputElement;
    fireEvent.change(titleInput, { target: { value: "操作系统实验" } });
    fireEvent.change(slugInput, { target: { value: "os-lab" } });
    fireEvent.change(teacherInput, { target: { value: "teacher_li" } });

    fireEvent.keyDown(createTab, { key: "End" });
    expect(document.activeElement).toBe(passwordTab);
    fireEvent.change(screen.getByLabelText("当前密码"), { target: { value: "old-secret-123" } });
    fireEvent.change(screen.getByLabelText("新密码"), { target: { value: "new-secret-123456" } });
    fireEvent.change(screen.getByLabelText("确认新密码"), { target: { value: "new-secret-123456" } });

    // Home returns to 用户管理 with search text preserved.
    fireEvent.keyDown(passwordTab, { key: "Home" });
    expect(document.activeElement).toBe(usersTab);
    expect(searchInput.value).toBe("李老师");

    // 创建课程 draft stays intact.
    fireEvent.keyDown(usersTab, { key: "ArrowRight" });
    expect(titleInput.value).toBe("操作系统实验");
    expect(slugInput.value).toBe("os-lab");
    expect(teacherInput.value).toBe("teacher_li");

    // Queue inspection is read-only and precedes password settings.
    fireEvent.keyDown(createTab, { key: "ArrowRight" });
    const queue = screen.getByRole("tab", { name: "判题排查" });
    expect(document.activeElement).toBe(queue);
    fireEvent.keyDown(queue, { key: "ArrowRight" });
    const audit = screen.getByRole("tab", { name: "操作审计" });
    expect(document.activeElement).toBe(audit);
    fireEvent.keyDown(audit, { key: "ArrowRight" });
    expect((screen.getByLabelText("当前密码") as HTMLInputElement).value).toBe("");
    expect((screen.getByLabelText("新密码") as HTMLInputElement).value).toBe("");
    expect((screen.getByLabelText("确认新密码") as HTMLInputElement).value).toBe("");

    // Wrap navigation both directions.
    fireEvent.keyDown(passwordTab, { key: "ArrowRight" });
    expect(document.activeElement).toBe(usersTab);
    fireEvent.keyDown(usersTab, { key: "ArrowLeft" });
    expect(document.activeElement).toBe(passwordTab);

    fireEvent.click(screen.getByRole("button", { name: "返回课程" }));
    expect(back).toHaveBeenCalledTimes(1);
  });

  it("keeps focusable row when cancelling unattempted reset, blocks Esc after receipt, paginates controller history, and guards last teacher", async () => {
    const showModalSpy = vi.fn(function (this: HTMLDialogElement) {
      this.open = true;
    });
    const closeSpy = vi.fn(function (this: HTMLDialogElement) {
      this.open = false;
    });
    HTMLDialogElement.prototype.showModal = showModalSpy;
    HTMLDialogElement.prototype.close = closeSpy;
    vi.spyOn(window, "confirm").mockReturnValue(true);

    let listFetches = 0;
    const historyPages: number[] = [];

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: string, init?: RequestInit) => {
        const method = init?.method ?? "GET";
        if (method === "GET" && input.startsWith("/api/v1/admin/users?")) {
          listFetches++;
          return directoryPage([
            {
              id: 1,
              username: "eduoj_admin",
              display_name: "平台管理员",
              global_role: "admin",
              is_active: true,
              password_version: 3,
              reset_status: "none",
            },
            {
              id: 9,
              username: "sole_teacher",
              display_name: "唯一教师",
              global_role: "user",
              is_active: true,
              password_version: 4,
              reset_status: "none",
            },
          ]);
        }
        if (method === "GET" && input.startsWith("/api/v1/admin/users/1/password-resets")) {
          const page = Number(new URL(input, "https://example.test").searchParams.get("page") ?? "1");
          historyPages.push(page);
          return ok({
            total: 11,
            items:
              page === 1
                ? [
                    {
                      id: 21,
                      actor: null,
                      status: "ended",
                      created_at: "2026-12-14T01:00:00Z",
                      expires_at: "2026-12-15T01:00:00Z",
                      ended_at: "2026-12-14T01:05:00Z",
                    },
                  ]
                : [
                    {
                      id: 11,
                      actor: null,
                      status: "expired",
                      created_at: "2026-12-10T01:00:00Z",
                      expires_at: "2026-12-11T01:00:00Z",
                      ended_at: null,
                    },
                  ],
          });
        }
        if (method === "POST" && input === "/api/v1/admin/users/9/reset-password") {
          return ok({ temporary_password: "qa-esc-protected-secret-32chars!" });
        }
        if (method === "PATCH" && input === "/api/v1/admin/users/9") {
          return errResp(409, "请先为该教师的课程指派另一名教师");
        }
        throw new Error(`Unexpected fetch: ${method} ${input}`);
      }),
    );

    render(<AdminPanel openCourse={vi.fn()} signedOut={vi.fn()} back={vi.fn()} />);
    await screen.findByText("唯一教师");
    expect(listFetches).toBe(1);

    // 1. Admin row only offers 重置记录 (no 重置密码 / 停用).
    expect(screen.getAllByRole("button", { name: "重置密码" })).toHaveLength(1);
    expect(screen.getAllByRole("button", { name: "停用" })).toHaveLength(1);

    // 2. Cancelling an unattempted reset dialog does NOT refetch/remount the table, preserving focus target.
    const resetTrigger = screen.getByRole("button", { name: "重置密码" });
    fireEvent.click(resetTrigger);
    expect(showModalSpy).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole("button", { name: "取消" }));
    expect(listFetches).toBe(1);
    expect(screen.getByRole("button", { name: "重置密码" })).toBe(resetTrigger);

    // 3. After temporary password is generated, Esc (cancel event) MUST NOT dismiss the dialog or lose the secret.
    fireEvent.click(resetTrigger);
    fireEvent.change(screen.getByLabelText("你的管理员密码"), { target: { value: "operator-pass-ok" } });
    fireEvent.click(screen.getByRole("button", { name: "确认重置" }));
    await screen.findByDisplayValue("qa-esc-protected-secret-32chars!");
    const dialog = document.querySelector("dialog.reset-dialog") as HTMLDialogElement;
    fireEvent(dialog, new Event("cancel", { cancelable: true }));
    expect(screen.getByDisplayValue("qa-esc-protected-secret-32chars!")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "我已保存，关闭" }));
    await waitFor(() => expect(screen.queryByDisplayValue("qa-esc-protected-secret-32chars!")).toBeNull());
    expect(listFetches).toBe(2);

    // 4. Reset history for eduoj_admin renders null actor as 控制机恢复 and supports pagination.
    fireEvent.click(screen.getAllByRole("button", { name: "重置记录" })[0]);
    await screen.findByText("控制机恢复");
    expect(screen.getByText(/用户修改密码或再次重置后/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "下一页" }));
    await screen.findByText("已过期");
    expect(historyPages).toEqual([1, 2]);
    fireEvent.click(screen.getByRole("button", { name: "关闭" }));

    // 5. Deactivating sole active teacher shows 409 alert and keeps user enabled.
    fireEvent.click(screen.getByRole("button", { name: "停用" }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("请先为该教师的课程指派另一名教师");
    expect(screen.getAllByText("已启用").length).toBeGreaterThanOrEqual(2);
  });

  it("clears admin panel state when switching accounts to an ordinary teacher user", async () => {
    let currentAccount: Record<string, unknown> | null = {
      id: 1,
      username: "eduoj_admin",
      display_name: "平台管理员",
      global_role: "admin",
    };

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: string, init?: RequestInit) => {
        const method = init?.method ?? "GET";
        if (input === "/api/v1/me") {
          return currentAccount ? ok(currentAccount) : errResp(401, "请登录");
        }
        if (input === "/api/v1/courses") {
          return ok([
            {
              id: 10,
              title: "Python 语言入门",
              status: "published",
              role: currentAccount?.global_role === "admin" ? "guest" : "teacher",
              visibility: "public",
              learning_open: true,
              enrollment_mode: "self",
            },
          ]);
        }
        if (input.startsWith("/api/v1/admin/courses?")) return directoryPage([]);
        if (input.startsWith("/api/v1/admin/users")) {
          return directoryPage([
            {
              id: 1,
              username: "eduoj_admin",
              display_name: "平台管理员",
              global_role: "admin",
              is_active: true,
              password_version: 2,
              reset_status: "none",
            },
          ]);
        }
        if (input === "/api/v1/auth/logout" && method === "POST") {
          currentAccount = null;
          return ok(null);
        }
        if (input === "/api/v1/auth/login" && method === "POST") {
          currentAccount = {
            id: 2,
            username: "teacher_a",
            display_name: "课程教师甲",
            global_role: "user",
          };
          return ok({ access_token: "teacher-token", expires_in: 1800 });
        }
        throw new Error(`Unexpected fetch: ${method} ${input}`);
      }),
    );

    render(<Classroom />);
    await screen.findByRole("heading", { name: "全部课程" });

    fireEvent.click(screen.getByRole("button", { name: "账号菜单" }));
    expect(screen.queryByRole("button", { name: "用户管理" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "管理员后台" }));
    await screen.findByRole("heading", { name: "管理员后台" });
    fireEvent.click(screen.getByRole("tab", { name: "课程管理" }));
    fireEvent.click(screen.getByRole("button", { name: "创建课程" }));
    fireEvent.change(screen.getByLabelText("课程名称"), { target: { value: "内部草稿课" } });

    fireEvent.click(screen.getByRole("button", { name: "账号菜单" }));
    fireEvent.click(screen.getByRole("button", { name: "退出" }));
    await screen.findByRole("heading", { name: "登录 EduOJ" });

    fireEvent.change(screen.getByLabelText("用户名或邮箱"), { target: { value: "teacher_a" } });
    fireEvent.change(screen.getByLabelText("密码"), { target: { value: "teacher-pass-123" } });
    fireEvent.click(screen.getByRole("button", { name: "登录" }));

    await screen.findByRole("heading", { name: "我的课程" });
    expect(screen.queryByRole("heading", { name: "管理员后台" })).toBeNull();
    expect(screen.queryByDisplayValue("内部草稿课")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "账号菜单" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "个人中心" })).toBeTruthy());
    expect(screen.queryByRole("button", { name: "管理员后台" })).toBeNull();
    expect(screen.queryByRole("button", { name: "用户管理" })).toBeNull();
    expect(screen.queryByRole("link", { name: "集群状态" })).toBeNull();
  });
});
