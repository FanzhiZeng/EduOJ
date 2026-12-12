import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { Grades } from "./Grades";
import { GradingPlan } from "./GradingPlan";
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

const baseDetail: Detail = {
  id: 9,
  title: "计分测试课",
  status: "published",
  role: "teacher",
  revision: 4,
  lessons: [],
  exercises: [
    {
      id: 11,
      title: "零提交练习",
      lesson_id: 1,
      time_limit_ms: 1000,
      memory_limit_mb: 128,
      prompt_md: "",
      samples: [],
      purpose: "practice",
      max_score: 10,
      revision: 1,
      effective_visible: true,
    },
  ],
  choices: [],
};

it("allows saving a zero-submission grading change without a reason and clears preview on PATCH 409", async () => {
  const refresh = vi.fn();
  let patchCount = 0;
  const fetcher = vi.fn(async (url: string, init?: RequestInit) => {
    if (url.endsWith("/preview")) {
      return json({
        preview_token: "tok-empty",
        impact: {
          before: { purpose: "practice", max_score: 10, included: false },
          after: { purpose: "graded", max_score: 25, included: true },
          old_max_total: 0,
          new_max_total: 25,
          has_submissions: false,
          affected_students: 0,
          effective_visible: true,
          examples: [],
        },
      });
    }
    if (init?.method === "PATCH") {
      patchCount++;
      if (patchCount === 1) {
        return json(null, 409, "预览缺失或成绩已变化，请重新预览");
      }
      return json({ course_revision: 5, revision: 2 });
    }
    throw new Error(`unexpected ${url}`);
  });
  vi.stubGlobal("fetch", fetcher);

  render(<GradingPlan detail={baseDetail} teacher refresh={refresh} />);
  fireEvent.click(screen.getByText("计分方案"));
  fireEvent.change(screen.getByLabelText("习题用途"), { target: { value: "graded" } });
  fireEvent.change(screen.getByLabelText("习题满分"), { target: { value: "25" } });
  fireEvent.click(screen.getByText("预览影响"));

  expect(await screen.findByText("课程满分 0 → 25 分")).toBeTruthy();
  expect(screen.getByLabelText(/选填/)).toBeTruthy();

  // First PATCH returns 409 -> clears preview and reverts button back to "预览影响".
  fireEvent.click(screen.getByText("确认保存方案"));
  expect(await screen.findByRole("alert")).toBeTruthy();
  expect(screen.getByText("预览影响")).toBeTruthy();
  expect(screen.queryByText("确认保存方案")).toBeNull();

  // Re-preview and save cleanly without entering a reason.
  fireEvent.click(screen.getByText("预览影响"));
  expect(await screen.findByText("确认保存方案")).toBeTruthy();
  fireEvent.click(screen.getByText("确认保存方案"));
  await waitFor(() => expect(refresh).toHaveBeenCalledOnce());
});

it("distinguishes real zero from absent scores, switches to trial view hiding GradingPlan, and reports CSV failures", async () => {
  const fetcher = vi.fn(async (url: string) => {
    if (url.endsWith("/gradebook/matrix")) {
      return json({
        class_view: true,
        trial_view: false,
        max_total: 100,
        average: 50,
        exercises: [{ id: 11, title: "编程题", max_score: 100, included: true }],
        rows: [
          { user_id: 2, username: "stu_zero", display_name: "零分同学", total: 0, scores: { 11: 0 } },
          { user_id: 3, username: "stu_none", display_name: "未交同学", total: 0, scores: {} },
        ],
        pass_rates: { 11: 0 },
      });
    }
    if (url.endsWith("/gradebook/matrix?scope=mine")) {
      return json({
        class_view: false,
        trial_view: true,
        max_total: 100,
        exercises: [{ id: 11, title: "编程题", max_score: 100, included: true }],
        rows: [{ user_id: 1, username: "teacher", display_name: "教师", total: 100, scores: { 11: 100 } }],
      });
    }
    if (url.endsWith("/gradebook.csv")) {
      return json(null, 403, "没有导出全班成绩的权限");
    }
    throw new Error(`unexpected ${url}`);
  });
  vi.stubGlobal("fetch", fetcher);

  const refresh = vi.fn();
  const { rerender } = render(<Grades course={9} staff plan={{ detail: baseDetail, teacher: true, refresh }} />);
  expect(await screen.findByText("零分同学")).toBeTruthy();
  expect(screen.getByText("未交同学")).toBeTruthy();
  expect(screen.getByLabelText("暂无有效成绩")).toBeTruthy();
  expect(screen.getByText("计分方案")).toBeTruthy();

  fireEvent.click(screen.getByText("刷新成绩"));
  expect(refresh).toHaveBeenCalledOnce();
  const updated = {...baseDetail,revision:5,exercises:baseDetail.exercises.map(e=>({...e,max_score:100,revision:2}))};
  rerender(<Grades course={9} staff plan={{detail:updated,teacher:true,refresh}}/>);
  expect(await screen.findByText(/满分 100 分/)).toBeTruthy();
  expect(fetcher.mock.calls.filter(([url])=>url.endsWith("/matrix"))).toHaveLength(2);

  // Trigger CSV failure and verify alert.
  fireEvent.click(screen.getByRole("button", { name: "导出全班 CSV" }));
  expect((await screen.findByRole("alert")).textContent).toContain("导出失败");

  // Switch to personal trial view -> GradingPlan hides and trial notice appears.
  fireEvent.click(screen.getByRole("button", { name: "查看我的成绩" }));
  expect(await screen.findByText("仅显示本人的试答，不计入学生成绩。")).toBeTruthy();
  expect(screen.queryByText("计分方案")).toBeNull();
});
