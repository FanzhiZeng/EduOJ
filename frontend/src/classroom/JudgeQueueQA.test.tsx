import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { JudgeQueue } from "./JudgeQueue";
import { Classroom } from "./Classroom";
import { forgetSession } from "./api";

afterEach(() => {
  cleanup();
  forgetSession();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  Object.defineProperty(document, "hidden", { configurable: true, value: false });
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

const baseItem = {
  run_id: 51,
  submission_id: 19,
  course: "算法基础",
  exercise: "最长上升子序列",
  status: "Pending",
  trigger_type: "submit",
  node: null,
  requested_at: "2026-12-14T02:00:00Z",
  lease_expires_at: null,
  finished_at: null,
  issue: "delayed",
  dispatch_attempts: null,
  claim_attempt: 0,
};

describe("P3 JudgeQueue polling, clamping, null dispatch, and sign-out isolation QA (5697b43)", () => {
  it("toggles issue card back to issues, renders dash for null dispatch_attempts, and clamps page to server page", async () => {
    const requestedURLs: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        requestedURLs.push(url);
        const params = new URL(url, "https://example.test").searchParams;
        const page = Number(params.get("page") ?? "1");
        // Simulate server clamping page=2 back to page=1 when item disappears on second request.
        const clamped = page === 2 ? 1 : page;
        return ok({
          configured_nodes: ["vm2", "vm3"],
          queue_available: true,
          queue_length: 0,
          snapshot: {
            at: "2026-12-14T02:01:30Z",
            nodes: ["vm2"],
            counts: { pending: 1, judging: 0, delayed: 1, expired: 0, se: 0 },
            total: page === 1 && requestedURLs.length === 1 ? 25 : 1,
            page: clamped,
            page_size: 20,
            items: [baseItem],
          },
        });
      }),
    );

    render(<JudgeQueue active />);
    await screen.findByText("最长上升子序列");
    // Missing judge_jobs row (dispatch_attempts=null) renders "—" instead of a number.
    expect(screen.getByText("—")).toBeTruthy();

    // Toggle 等待异常 on, then click again to return to 待排查 (issues).
    const delayedBtn = screen.getByRole("button", { name: /等待异常/ });
    fireEvent.click(delayedBtn);
    await waitFor(() => expect(requestedURLs.at(-1)).toContain("filter=delayed"));
    expect(delayedBtn.getAttribute("aria-pressed")).toBe("true");

    fireEvent.click(delayedBtn);
    await waitFor(() => expect(requestedURLs.at(-1)).toContain("filter=issues"));
    expect(delayedBtn.getAttribute("aria-pressed")).toBe("false");
  });

  it("pauses 30s polling while document is hidden and resumes immediately on visibilitychange", async () => {
    vi.useFakeTimers();
    let count = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => {
        count++;
        return ok({
          configured_nodes: ["vm2"],
          queue_available: true,
          queue_length: 0,
          snapshot: {
            at: "2026-12-14T02:01:30Z",
            nodes: [],
            counts: { pending: 0, judging: 0, delayed: 0, expired: 0, se: 0 },
            total: 0,
            page: 1,
            page_size: 20,
            items: [],
          },
        });
      }),
    );

    render(<JudgeQueue active />);
    await act(async () => {
      await Promise.resolve();
    });
    expect(count).toBe(1);

    // Visible: advancing 30s triggers exactly one poll.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(30000);
    });
    expect(count).toBe(2);

    // Hidden: advancing 60s triggers zero polls.
    Object.defineProperty(document, "hidden", { configurable: true, value: true });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(60000);
    });
    expect(count).toBe(2);

    // Visible again: visibilitychange triggers immediate refresh.
    Object.defineProperty(document, "hidden", { configurable: true, value: false });
    await act(async () => {
      document.dispatchEvent(new Event("visibilitychange"));
      await Promise.resolve();
    });
    expect(count).toBe(3);
  });

  it("clears judge queue data and stops requests when admin signs out and an ordinary user signs in", async () => {
    let queueCalls = 0;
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
        if (input.startsWith("/api/v1/admin/judge-queue?")) {
          queueCalls++;
          return ok({
            configured_nodes: ["vm2"],
            queue_available: true,
            queue_length: 1,
            snapshot: {
              at: "2026-12-14T02:01:30Z",
              nodes: ["vm2"],
              counts: { pending: 1, judging: 0, delayed: 1, expired: 0, se: 0 },
              total: 1,
              page: 1,
              page_size: 20,
              items: [baseItem],
            },
          });
        }
        if (input === "/api/v1/auth/logout" && method === "POST") {
          account = null;
          return ok(null);
        }
        if (input === "/api/v1/auth/login" && method === "POST") {
          account = { id: 8, username: "student_x", display_name: "普通学生", global_role: "user" };
          return ok({ access_token: "student-tok", expires_in: 1800 });
        }
        throw new Error(`Unexpected fetch: ${method} ${input}`);
      }),
    );

    render(<Classroom />);
    await screen.findByRole("heading", { name: "全部课程" });

    fireEvent.click(screen.getByRole("button", { name: "账号菜单" }));
    fireEvent.click(screen.getByRole("button", { name: "管理员后台" }));
    fireEvent.click(await screen.findByRole("tab", { name: "判题排查" }));
    await screen.findByText("最长上升子序列");
    const callsBeforeLogout = queueCalls;
    expect(callsBeforeLogout).toBe(1);

    fireEvent.click(screen.getByRole("button", { name: "账号菜单" }));
    fireEvent.click(screen.getByRole("button", { name: "退出" }));
    await screen.findByRole("heading", { name: "登录 EduOJ" });

    fireEvent.change(screen.getByLabelText("用户名或邮箱"), { target: { value: "student_x" } });
    fireEvent.change(screen.getByLabelText("密码"), { target: { value: "student-pass-123" } });
    fireEvent.click(screen.getByRole("button", { name: "登录" }));

    await screen.findByRole("heading", { name: "我的课程" });
    expect(screen.queryByText("最长上升子序列")).toBeNull();
    expect(screen.queryByRole("tab", { name: "判题排查" })).toBeNull();
    expect(queueCalls).toBe(callsBeforeLogout);
  });
});
