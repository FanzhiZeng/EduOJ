import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { AuditLog } from "./AuditLog";
import { Classroom } from "./Classroom";
import { forgetSession } from "./api";

afterEach(() => {
  cleanup();
  forgetSession();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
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

const stamp = "2026-12-14T03:00:00Z";

describe("A07 Global AuditLog UI, dirty-draft hints, role transitions, and account switch QA (519f55f)", () => {
  it("shows unapplied filter hint, resets as_of on 查看最新 and 重置, and renders scope disclosure and edge rows", async () => {
    const queries: URLSearchParams[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (path: string) => {
        const q = new URL(path, "https://example.test").searchParams;
        queries.push(q);
        return ok({
          total: 25,
          page: Number(q.get("page") ?? "1"),
          page_size: 20,
          started_at: stamp,
          as_of: stamp,
          items: [
            {
              source: "platform",
              event_id: 10,
              occurred_at: stamp,
              category: "auth",
              action: "auth.rejected",
              outcome: "failure",
              actor_id: null,
              actor: null,
              course_id: null,
              course: null,
              course_slug: null,
              target_type: "user",
              target_id: null,
              target: null,
              revision: null,
              previous_role: null,
              new_role: null,
            },
            {
              source: "course",
              event_id: 11,
              occurred_at: stamp,
              category: "course",
              action: "member.change",
              outcome: "success",
              actor_id: 1,
              actor: "eduoj_admin",
              course_id: 2,
              course: "算法基础",
              course_slug: "algo",
              target_type: "user",
              target_id: 9,
              target: "stu_9",
              revision: 4,
              previous_role: null,
              new_role: "student",
            },
            {
              source: "course",
              event_id: 12,
              occurred_at: stamp,
              category: "course",
              action: "member.change",
              outcome: "success",
              actor_id: 1,
              actor: "eduoj_admin",
              course_id: 2,
              course: "算法基础",
              course_slug: "algo",
              target_type: "user",
              target_id: 8,
              target: "teacher_8",
              revision: 5,
              previous_role: "teacher",
              new_role: null,
            },
          ],
        });
      }),
    );

    render(<AuditLog />);
    await screen.findByText("共 25 条");

    // Unknown-account login rejection displays 身份未验证 + 未匹配账号 + 失败.
    expect(screen.getByText("身份未验证")).toBeTruthy();
    expect(screen.getByText("未匹配账号")).toBeTruthy();
    expect(screen.getByRole("cell", { name: "失败" })).toBeTruthy();

    // Role transition edge labels: 未加入 → 学生 and 教师 → 已移除.
    expect(screen.getByText("未加入 → 学生")).toBeTruthy();
    expect(screen.getByText("教师 → 已移除")).toBeTruthy();

    // Scope disclosure clearly documents start time & coverage limits.
    expect(screen.getByText(/失败记录仅覆盖登录凭据验证失败/)).toBeTruthy();

    // Changing a filter input without submitting shows dirty hint.
    fireEvent.change(screen.getByLabelText("操作结果"), { target: { value: "failure" } });
    expect(screen.getByText("条件已变更，请点击查询")).toBeTruthy();

    // Paging keeps the committed query (result="") and anchors as_of.
    fireEvent.click(screen.getByRole("button", { name: "下一页" }));
    await waitFor(() => expect(queries.at(-1)?.get("page")).toBe("2"));
    expect(queries.at(-1)?.get("as_of")).toBe(stamp);
    expect(queries.at(-1)?.get("result")).toBe("");

    // Clicking 查看最新 applies current draft and clears as_of to fetch fresh snapshot.
    fireEvent.click(screen.getByRole("button", { name: "查看最新" }));
    await waitFor(() => expect(queries.at(-1)?.get("result")).toBe("failure"));
    expect(queries.at(-1)?.get("as_of")).toBe("");
    expect(queries.at(-1)?.get("page")).toBe("1");

    // Clicking 重置 restores initial filters and clears draft.
    fireEvent.click(screen.getByRole("button", { name: "重置" }));
    await waitFor(() => expect(queries.at(-1)?.get("result")).toBe(""));
    expect((screen.getByLabelText("操作结果") as HTMLSelectElement).value).toBe("");
  });

  it("clears audit log data when admin signs out and a course teacher signs in", async () => {
    let auditCalls = 0;
    let account: Record<string, unknown> | null = {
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
          return account ? ok(account) : errResp(401, "请登录");
        }
        if (input === "/api/v1/courses") {
          return ok([]);
        }
        if (input.startsWith("/api/v1/admin/users?")) {
          return ok({ items: [], total: 0, page: 1, page_size: 20 });
        }
        if (input.startsWith("/api/v1/admin/audit?")) {
          auditCalls++;
          return ok({
            total: 1,
            page: 1,
            page_size: 20,
            started_at: stamp,
            as_of: stamp,
            items: [
              {
                source: "reset",
                event_id: 99,
                occurred_at: stamp,
                category: "account",
                action: "account.reset",
                outcome: "success",
                actor_id: 1,
                actor: "eduoj_admin",
                course_id: null,
                course: null,
                course_slug: null,
                target_type: "user",
                target_id: 7,
                target: "secret_target_user",
                revision: null,
                previous_role: null,
                new_role: null,
              },
            ],
          });
        }
        if (input === "/api/v1/auth/logout" && method === "POST") {
          account = null;
          return ok(null);
        }
        if (input === "/api/v1/auth/login" && method === "POST") {
          account = { id: 3, username: "course_teacher", display_name: "授课教师", global_role: "user" };
          return ok({ access_token: "teacher-tok", expires_in: 1800 });
        }
        throw new Error(`Unexpected fetch: ${method} ${input}`);
      }),
    );

    render(<Classroom />);
    await screen.findByRole("heading", { name: "全部课程" });

    fireEvent.click(screen.getByRole("button", { name: "账号菜单" }));
    fireEvent.click(screen.getByRole("button", { name: "管理员后台" }));
    fireEvent.click(await screen.findByRole("tab", { name: "操作审计" }));
    await screen.findByText("secret_target_user");
    expect(auditCalls).toBe(1);

    fireEvent.click(screen.getByRole("button", { name: "账号菜单" }));
    fireEvent.click(screen.getByRole("button", { name: "退出" }));
    await screen.findByRole("heading", { name: "登录 EduOJ" });

    fireEvent.change(screen.getByLabelText("用户名或邮箱"), { target: { value: "course_teacher" } });
    fireEvent.change(screen.getByLabelText("密码"), { target: { value: "teacher-pass-123" } });
    fireEvent.click(screen.getByRole("button", { name: "登录" }));

    await screen.findByRole("heading", { name: "我的课程" });
    expect(screen.queryByText("secret_target_user")).toBeNull();
    expect(screen.queryByRole("tab", { name: "操作审计" })).toBeNull();
    expect(auditCalls).toBe(1);
  });
});
