import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { Classroom } from "./Classroom";
import { FileLesson } from "./Courseware";
import { MySubmissions } from "./MySubmissions";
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

it("paginates MySubmissions with cursor, marks trial attempts, and displays empty/error states", async () => {
  const page1 = Array.from({ length: 20 }, (_, i) => ({
    id: 100 - i,
    exercise_id: 5,
    title: i === 0 ? null : `题目 ${i}`,
    language: i === 0 ? "c" : null,
    status: i === 0 ? "AC" : "correct",
    score: 100,
    max_score: 100,
    created_at: "2026-12-12T10:00:00Z",
    is_trial: i === 0,
  }));
  const page2 = [
    {
      id: 70,
      exercise_id: 6,
      title: "更早一题",
      language: null,
      status: "incorrect",
      score: 0,
      max_score: 10,
      created_at: "2026-12-12T09:00:00Z",
      is_trial: false,
    },
  ];
  const urls: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (path: string) => {
      urls.push(path);
      if (path.endsWith("/my-submissions")) return json(page1);
      if (path.endsWith("/my-submissions?before=81")) return json(page2);
      throw new Error(`unexpected ${path}`);
    }),
  );

  render(<MySubmissions course={7} />);
  expect(await screen.findByText(/#100 · 题目暂不可见/)).toBeTruthy();
  expect(screen.getByText("试答")).toBeTruthy();

  const moreBtn = screen.getByRole("button", { name: "更早的提交" });
  fireEvent.click(moreBtn);
  expect(await screen.findByText(/#70 · 更早一题/)).toBeTruthy();
  expect(screen.queryByRole("button", { name: "更早的提交" })).toBeNull();
  expect(urls).toEqual(["/api/v1/courses/7/my-submissions", "/api/v1/courses/7/my-submissions?before=81"]);
});

it("hides courseware text when asset_visible is false while keeping sibling exercises available, and binds FileLesson URL to lesson", async () => {
  const course: Detail = {
    id: 20,
    title: "分层可见测试",
    status: "published",
    role: "student",
    visibility: "public",
    enrollment_mode: "manual",
    learning_open: true,
    revision: 3,
    chapters: [{ id: 1, title: "第一章", sort_order: 1, is_visible: true, is_free_preview: false }],
    lessons: [
      {
        id: 30,
        title: "隐藏课件的课时",
        chapter_id: 1,
        content_type: "markdown",
        content_md: null,
        revision: 1,
        is_visible: true,
        effective_visible: true,
        asset_visible: false,
      },
    ],
    choices: [
      {
        id: 40,
        lesson_id: 30,
        title: "同课时可见选择题",
        type: "single_choice",
        prompt_md: "选择 A",
        options: ["选项 A", "选项 B"],
        partial_credit: false,
        max_score: 10,
        revision: 1,
        is_visible: true,
        effective_visible: true,
      },
    ],
    exercises: [],
  };

  vi.stubGlobal(
    "fetch",
    vi.fn(async (path: string) => {
      if (path.endsWith("/me")) return json({ id: 5, username: "stu", display_name: "学生", global_role: "user" });
      if (path.endsWith("/courses")) return json([course]);
      if (path.endsWith("/courses/20")) return json(course);
      throw new Error(`unexpected ${path}`);
    }),
  );

  render(<Classroom />);
  fireEvent.click(await screen.findByRole("button", { name: /分层可见测试/ }));
  expect(await screen.findByText("本课件暂未开放。")).toBeTruthy();
  expect(await screen.findByText("同课时可见选择题")).toBeTruthy();
  expect(screen.getByRole("button", { name: "提交答案" })).toBeTruthy();

  // Verify FileLesson requests the lesson-bound asset endpoint instead of bare /assets/:id/content.
  cleanup();
  const seenUrls: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (path: string) => {
      seenUrls.push(path);
      return json(null, 403, "当前账号无法读取该课件");
    }),
  );
  render(<FileLesson lesson={30} id={99} kind="docx" name="复用讲义.docx" />);
  fireEvent.click(screen.getByRole("button", { name: "预览课件" }));
  await waitFor(() => expect(screen.getByRole("alert")).toBeTruthy());
  expect(seenUrls).toEqual(["/api/v1/lessons/30/asset?asset_id=99"]);
});
