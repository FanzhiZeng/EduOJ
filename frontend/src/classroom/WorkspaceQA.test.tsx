import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { Classroom } from "./Classroom";
import { Review } from "./Review";
import { forgetSession, type Detail } from "./api";

const json = (data: unknown, status = 200, message = "ok") =>
  new Response(JSON.stringify({ code: status < 400 ? 0 : 1, data, message }), {
    status,
    headers: { "Content-Type": "application/json" },
  });

afterEach(() => {
  cleanup();
  forgetSession();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

it("lets a TA preview an archived course read-only, hides teacher-only controls, and preserves archived read-only on return", async () => {
  const taArchived: Detail = {
    id: 12,
    title: "归档课程",
    status: "archived",
    archived_at: "2026-12-12T08:00:00Z",
    role: "ta",
    visibility: "private",
    enrollment_mode: "manual",
    learning_open: true,
    revision: 5,
    chapters: [{ id: 1, title: "第一章", sort_order: 1, is_visible: true, is_free_preview: false }],
    lessons: [
      {
        id: 10,
        title: "复习课时",
        chapter_id: 1,
        content_type: "markdown",
        content_md: "归档复习正文",
        revision: 1,
        is_visible: true,
        asset_visible: true,
        effective_visible: true,
      },
      {
        id: 11,
        title: "隐藏草稿",
        chapter_id: 1,
        content_type: "markdown",
        content_md: "隐藏草稿内容",
        revision: 1,
        is_visible: false,
        asset_visible: false,
        effective_visible: false,
      },
    ],
    choices: [],
    exercises: [],
  };
  const studentArchived: Detail = {
    ...taArchived,
    role: "student",
    lessons: [taArchived.lessons[0]],
  };

  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method && init.method !== "GET") throw new Error("unexpected write");
      if (url.endsWith("/me")) return json({ id: 3, username: "ta1", display_name: "助教甲", global_role: "user" });
      if (url.endsWith("/courses")) return json([taArchived]);
      if (url.endsWith("/courses/12")) return json(taArchived);
      if (url.endsWith("/courses/12?view=student")) return json(studentArchived);
      throw new Error(`unexpected ${url}`);
    }),
  );

  render(<Classroom />);
  fireEvent.click(await screen.findByRole("button", { name: /归档课程/ }));
  expect(await screen.findByText(/本课助教 · 停止招生/)).toBeTruthy();
  expect(screen.getByText("私有课")).toBeTruthy();
  expect(screen.getAllByText("已归档").length).toBeGreaterThan(0);
  expect(screen.queryByRole("button", { name: "开始授课" })).toBeNull();
  expect(screen.queryByRole("button", { name: "关闭学习入口" })).toBeNull();
  expect(screen.queryByRole("button", { name: /新增课时/ })).toBeNull();

  fireEvent.click(screen.getByRole("button", {name:"隐藏草稿"}));
  expect(screen.getByText("隐藏草稿内容")).toBeTruthy();
  // Enter read-only student view on archived course -> hidden draft disappears.
  fireEvent.click(screen.getByRole("button", { name: "查看学生视图" }));
  expect(await screen.findByText("学生视图 · 只读")).toBeTruthy();
  expect(await screen.findByText("归档复习正文")).toBeTruthy();
  expect(screen.queryByText("隐藏草稿内容")).toBeNull();
  expect(screen.queryByRole("button", {name:"隐藏草稿"})).toBeNull();
  expect(screen.queryByRole("button", { name: "课程成员" })).toBeNull();

  // Return to archived staff workbench -> staff tabs return, still read-only.
  fireEvent.click(screen.getByRole("button", { name: "返回教学工作台" }));
  expect(await screen.findByText("隐藏草稿内容")).toBeTruthy();
  expect(screen.getByRole("button", { name: "课程成员" })).toBeTruthy();
  expect(screen.queryByRole("button", { name: /新增课时/ })).toBeNull();
});

it("displays trial badges, pending identity hints, and original max_score snapshots in Review", async () => {
  const course: Detail = {
    id: 12,
    title: "审阅课程",
    status: "published",
    role: "teacher",
    learning_open: true,
    revision: 3,
    lessons: [],
    exercises: [{ id: 1, lesson_id: 1, title: "编程题", prompt_md: "", time_limit_ms: 1000, memory_limit_mb: 128, samples: [], max_score: 250 }],
  };
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      if (url.includes("/courses/12/submissions")) {
        return json([
          { id: 101, exercise_id: 1, title: "编程题", username: "ta1", display_name: "助教甲", language: "python3", status: "WA", score: 0, max_score: 100, is_trial: true, created_at: "2026-12-12T10:00:00Z" },
          { id: 102, exercise_id: 1, title: "编程题", username: "legacy", display_name: "历史账号", language: "c", status: "SE", score: null, max_score: 100, is_trial: null, created_at: "2026-12-12T10:01:00Z" },
        ]);
      }
      throw new Error(`unexpected ${url}`);
    }),
  );

  render(<Review course={course} />);
  await waitFor(() => expect(screen.getByText("助教甲")).toBeTruthy());
  expect(screen.getByText("试答")).toBeTruthy();
  expect(screen.getByText("身份待核对")).toBeTruthy();
  expect(screen.getByText("/ 100").parentElement?.textContent).toBe("0 / 100");
  expect(screen.getByText("—")).toBeTruthy();
});
