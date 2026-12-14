import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { Classroom } from "./Classroom";
import { Dashboard } from "../pages/Dashboard";
import { forgetSession } from "./api";
import type { SampleNode } from "../pages/metrics";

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
    status,
    headers: { "Content-Type": "application/json" },
  });

describe("P2 CourseDirectory workspace roundtrip and Dashboard edge cases QA (d254663)", () => {
  it("preserves CourseDirectory filters across CoursePage roundtrip, refetches on return, and creates a course inline", async () => {
    let courseFetches = 0;
    let created = false;
    const seenCourseQueries: URLSearchParams[] = [];

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: string, init?: RequestInit) => {
        const method = init?.method ?? "GET";
        if (input === "/api/v1/me") {
          return ok({
            id: 1,
            username: "eduoj_admin",
            display_name: "平台管理员",
            global_role: "admin",
          });
        }
        if (input === "/api/v1/courses" && method === "GET") {
          return ok([
            {
              id: 9,
              title: "算法设计",
              status: "published",
              role: "guest",
              visibility: "private",
              learning_open: true,
              enrollment_mode: "manual",
            },
          ]);
        }
        if (input === "/api/v1/courses" && method === "POST") {
          created = true;
          return ok({ id: 12 });
        }
        if (input.startsWith("/api/v1/admin/users?")) {
          return ok({
            items: [
              {
                id: 1,
                username: "eduoj_admin",
                display_name: "平台管理员",
                global_role: "admin",
                is_active: true,
                password_version: 2,
                reset_status: "none",
              },
            ],
            total: 1,
            page: 1,
            page_size: 20,
          });
        }
        if (input.startsWith("/api/v1/admin/courses?")) {
          courseFetches++;
          seenCourseQueries.push(new URL(input, "https://example.test").searchParams);
          const items = [
            {
              id: 9,
              title: "算法设计",
              slug: "algo",
              teachers: [{ username: "li_edu", display_name: "李老师" }],
              student_count: 15,
              status: "open",
              visibility: "private",
            },
          ];
          if (created) {
            items.unshift({
              id: 12,
              title: "编译原理",
              slug: "compiler",
              teachers: [{ username: "li_edu", display_name: "李老师" }],
              student_count: 0,
              status: "closed",
              visibility: "private",
            });
          }
          return ok({ items, total: items.length, page: 1, page_size: 20 });
        }
        if (input === "/api/v1/courses/9" && method === "GET") {
          return ok({
            id: 9,
            title: "算法设计",
            status: "published",
            role: "guest",
            visibility: "private",
            revision: 3,
            learning_open: true,
            enrollment_mode: "manual",
            chapters: [],
            lessons: [],
            exercises: [],
            choices: [],
          });
        }
        throw new Error(`Unexpected fetch: ${method} ${input}`);
      }),
    );

    render(<Classroom />);
    await screen.findByRole("heading", { name: "全部课程" });

    fireEvent.click(screen.getByRole("button", { name: "账号菜单" }));
    fireEvent.click(screen.getByRole("button", { name: "管理员后台" }));
    await screen.findByRole("heading", { name: "管理员后台" });

    // Switch to 课程管理 and apply a visibility filter.
    fireEvent.click(screen.getByRole("tab", { name: "课程管理" }));
    await screen.findByText("算法设计");
    fireEvent.change(screen.getByLabelText("课程可见范围"), { target: { value: "private" } });
    await waitFor(() => expect(seenCourseQueries.at(-1)?.get("visibility")).toBe("private"));
    const fetchesBeforeOpen = courseFetches;

    // Open course workspace -> CoursePage shows back button to 课程管理 and updates document.title.
    fireEvent.click(screen.getByRole("button", { name: "进入工作台 · 算法设计" }));
    await screen.findByRole("heading", { name: "算法设计" });
    expect(document.title).toBe("课程内容 · EduOJ");

    // Return to 课程管理 -> preserves visibility=private filter AND automatically refetches latest data.
    fireEvent.click(screen.getByRole("button", { name: "← 课程管理" }));
    await waitFor(() => expect(courseFetches).toBeGreaterThan(fetchesBeforeOpen));
    expect((screen.getByLabelText("课程可见范围") as HTMLSelectElement).value).toBe("private");
    expect(seenCourseQueries.at(-1)?.get("visibility")).toBe("private");

    // Create a new course inline -> form collapses, status notice displays, and new course appears.
    fireEvent.click(screen.getByRole("button", { name: "创建课程" }));
    fireEvent.change(screen.getByLabelText("课程名称"), { target: { value: "编译原理" } });
    fireEvent.change(screen.getByLabelText("课程标识"), { target: { value: "compiler" } });
    fireEvent.change(screen.getByLabelText("首位教师的用户名或邮箱"), { target: { value: "li_edu" } });
    fireEvent.click(screen.getByRole("button", { name: "确认创建" }));

    await screen.findByText(/已创建「编译原理」/);
    await screen.findByText("编译原理");
    expect(document.getElementById("course-builder")?.hasAttribute("hidden")).toBe(true);
  });

  it("handles 503 unavailable status safely and collapses/expands >5 incidents across range switches", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => errResp(503, "集群尚未启用采样")),
    );

    const { unmount } = render(<Dashboard status={{ kind: "ready", node: "vm2" }} attempt={1} retry={() => {}} cluster />);
    await screen.findByText("暂时无法读取监测数据");
    expect(screen.getByText("此时段暂无可用的监测记录。")).toBeTruthy();
    expect(screen.getAllByText("暂无采样")).toHaveLength(4);
    unmount();

    // 7 distinct incidents in 1h window -> initially shows 5 + "查看全部 7 条", expands and resets on range switch.
    const at = 1797210000;
    const pattern = "01010101010101".padStart(1440, "1");
    const okSeries = "1".repeat(1440);
    const nodes: SampleNode[] = [
      { name: "vm2", last: at, api: pattern, database: okSeries, cache: okSeries, sandbox: okSeries },
      { name: "vm3", last: at, api: okSeries, database: okSeries, cache: okSeries, sandbox: okSeries },
    ];
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => ok({ at, nodes })),
    );

    render(<Dashboard status={{ kind: "ready", node: "vm2" }} attempt={1} retry={() => {}} cluster />);
    const expandBtn = await screen.findByRole("button", { name: "查看全部 7 条" });
    expect(document.querySelectorAll(".status-events li")).toHaveLength(5);

    fireEvent.click(expandBtn);
    expect(document.querySelectorAll(".status-events li")).toHaveLength(7);
    expect(screen.getByRole("button", { name: "收起" })).toBeTruthy();

    // Switching time window resets expanded state back to collapsed 5 items.
    fireEvent.click(screen.getByRole("button", { name: "近 24 小时" }));
    expect(document.querySelectorAll(".status-events li")).toHaveLength(5);

    // Keyboard slider navigation updates aria-valuetext without throwing.
    const slider = screen.getAllByRole("slider")[0] as HTMLInputElement;
    fireEvent.focus(slider);
    fireEvent.change(slider, { target: { value: "58" } });
    expect(slider.getAttribute("aria-valuetext")).toContain("次通过");
    fireEvent.keyDown(slider, { key: "Escape" });
  });
});
