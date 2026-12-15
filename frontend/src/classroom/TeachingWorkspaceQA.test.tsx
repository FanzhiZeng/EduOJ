import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Classroom } from "./Classroom";
import { Grades } from "./Grades";
import { ManageCourse } from "./Management";
import { Review } from "./Review";
import { forgetSession, type Detail } from "./api";

const json = (data: unknown, status = 200) =>
  new Response(JSON.stringify({ code: 0, message: "ok", data }), {
    status,
    headers: { "Content-Type": "application/json" },
  });

function stubMatchMedia(matches: boolean) {
  vi.stubGlobal(
    "matchMedia",
    vi.fn((query: string) => ({
      matches,
      media: query,
      onchange: null,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(),
    }))
  );
}

afterEach(() => {
  cleanup();
  forgetSession();
  sessionStorage.clear();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("Batch 3 teaching workspace QA (grades, review, roster and permissions)", () => {
  it("enforces C05-C10 and D01-D04 boundaries for TA active courses and archived teacher courses", async () => {
    const patches: unknown[] = [];
    const members = [
      { id: 1, display_name: "主讲教师", username: "lead_teacher", role: "teacher" },
      { id: 2, display_name: "助教甲", username: "ta_one", role: "ta" },
      { id: 3, display_name: "学生乙", username: "stu_two", role: "student" },
    ];
    const activeCourse: Detail = {
      id: 10,
      title: "算法基础",
      description: "简介原文",
      role: "ta",
      status: "published",
      visibility: "public",
      enrollment_mode: "self",
      learning_open: true,
      revision: 4,
      lessons: [],
      exercises: [],
    };

    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        if (url.endsWith("/members")) return json(members);
        if (url.endsWith("/courses/10") && init?.method === "PATCH") {
          patches.push(JSON.parse(String(init.body)));
          return json(null);
        }
        if (url.endsWith("/courses/10/restore") && init?.method === "POST") {
          return json(null);
        }
        throw new Error(url);
      })
    );

    const refresh = vi.fn();
    const { rerender } = render(
      <ManageCourse course={activeCourse} manageMembers={false} refresh={refresh} back={vi.fn()} />
    );

    // TA can access course settings (C05/C06): switching to private clears self enrollment option.
    await screen.findByText("学生乙");
    expect(screen.queryByText("归档与删除")).toBeNull();
    expect(screen.queryByRole("button", { name: "移除" })).toBeNull();
    fireEvent.click(screen.getByText("课程设置"));
    fireEvent.change(screen.getByLabelText("课程展示"), { target: { value: "private" } });
    expect((screen.getByLabelText("加入方式") as HTMLSelectElement).value).toBe("manual");
    fireEvent.click(screen.getByRole("button", { name: "保存设置" }));
    await waitFor(() =>
      expect(patches).toEqual([
        expect.objectContaining({ visibility: "private", enrollment_mode: "manual", revision: 4 }),
      ])
    );
    expect(refresh).toHaveBeenCalledTimes(1);

    // Archived course for teacher: roster search stays read-only; member add/remove & settings hidden; restore/delete exposed.
    const archivedCourse: Detail = {
      ...activeCourse,
      role: "teacher",
      status: "archived",
      archived_at: "2026-12-01T00:00:00Z",
    };
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(true);
    rerender(<ManageCourse course={archivedCourse} manageMembers={true} refresh={refresh} back={vi.fn()} />);

    expect(screen.queryByRole("form", { name: "成员操作" })).toBeNull();
    expect(screen.queryByText("课程设置")).toBeNull();
    expect(screen.queryByRole("button", { name: "移除" })).toBeNull();
    fireEvent.change(screen.getByRole("searchbox", { name: "查找成员" }), { target: { value: "lead_teacher" } });
    expect(screen.getByText("匹配 1 人")).toBeTruthy();

    fireEvent.click(screen.getByText("解除归档与删除"));
    fireEvent.click(screen.getByRole("button", { name: "解除归档" }));
    expect(confirm).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(refresh).toHaveBeenCalledTimes(2));
  });

  it("handles mobile review filter collapse with focus return, guards dirty inline rejudge, and keeps archived reviews read-only (E03-E04)", async () => {
    stubMatchMedia(true);
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);

    const reviewCourse: Detail = {
      id: 12,
      title: "程序审阅课",
      role: "ta",
      status: "published",
      learning_open: true,
      lessons: [],
      exercises: [
        { id: 60, lesson_id: 1, title: "图论最短路_LongProblemTitleForNarrowScreens", prompt_md: "", time_limit_ms: 1000, memory_limit_mb: 64, samples: [] },
      ],
    };

    const pageRows = [
      { id: 101, title: reviewCourse.exercises[0].title, display_name: "学生零分", username: "zero_stu", language: "python3", status: "WA", score: 0, max_score: 50, is_trial: false, created_at: "2026-12-14T00:00:00Z" },
      { id: 102, title: reviewCourse.exercises[0].title, display_name: "教职试答", username: "ta_user", language: "cpp", status: "Pending", score: null, max_score: 50, is_trial: true, created_at: "2026-12-14T00:01:00Z" },
      { id: 103, title: reviewCourse.exercises[0].title, display_name: "历史用户", username: "legacy_u", language: "c", status: "AC", score: 50, max_score: 50, is_trial: null, created_at: "2026-12-14T00:02:00Z" },
    ];

    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        if (url.endsWith("/submissions/101/runs")) {
          return json({
            language: "python3",
            source_code: "print(0)",
            current_run_id: 901,
            runs: [
              {
                run_id: 901,
                trigger_type: "rejudge",
                triggered_by: "ta_user",
                reason: "修复测试点边界",
                requested_at: "2026-12-14T00:05:00Z",
                status: "WA",
                score: 0,
                max_score: 50,
                testcase_version: 2,
                grading_rule_version: 1,
                time_limit_ms: 1000,
                memory_limit_mb: 64,
                cases: [],
              },
            ],
          });
        }
        if (url.endsWith("/submissions/103/runs")) {
          return json({ language: "c", source_code: "int main(){return 0;}", current_run_id: 903, runs: [] });
        }
        return json(pageRows);
      })
    );

    const { rerender } = render(
      <div
        className="workspace"
        onChangeCapture={(e) => {
          (e.target as HTMLElement).closest("form:not(.choice-answer,.code-answer,.review-filter)")?.setAttribute("data-edited", "true");
        }}
      >
        <Review course={reviewCourse} />
      </div>
    );

    // On mobile, filters start collapsed.
    const filterDetails = document.querySelector("details.review-filters") as HTMLDetailsElement;
    expect(filterDetails.open).toBe(false);

    // Check score zero vs null, trial tag, and unknown trial status rendering.
    const row101 = (await screen.findByRole("button", { name: "#101" })).closest("tr")!;
    expect(within(row101).getByText("0")).toBeTruthy();
    expect(within(row101).getByText("/ 50")).toBeTruthy();
    const row102 = screen.getByRole("button", { name: "#102" }).closest("tr")!;
    expect(within(row102).getByText("—")).toBeTruthy();
    expect(within(row102).getByText("试答")).toBeTruthy();
    const row103 = screen.getByRole("button", { name: "#103" }).closest("tr")!;
    expect(within(row103).getByText("身份待核对")).toBeTruthy();

    // Expand filters on mobile, pick problem, submit -> collapses filters, restores focus to summary, enables whole-problem rejudge.
    const filterSummary = filterDetails.querySelector("summary")!;
    fireEvent.click(filterSummary);
    filterDetails.open = true;
    fireEvent.change(screen.getByLabelText("编程题"), { target: { value: "60" } });
    expect(screen.queryByText(/整题重判 ·/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "筛选" }));
    expect(await screen.findByText(/整题重判 ·/)).toBeTruthy();
    expect(document.activeElement).toBe(filterSummary);
    expect(filterSummary.textContent).toContain("已应用 1 项");

    // Expand #101 inline, type an unsaved rejudge reason -> toggling to #103 or collapsing #101 is blocked while confirm=false.
    fireEvent.click(screen.getByRole("button", { name: "#101" }));
    expect(await screen.findByText("print(0)")).toBeTruthy();
    expect(screen.getByText(/修复测试点边界/)).toBeTruthy();

    const inlineReason = within(document.querySelector(".review-detail") as HTMLElement).getByLabelText("重判原因（选填）");
    fireEvent.change(inlineReason, { target: { value: "待确认单条重判原因" } });
    fireEvent.click(screen.getByRole("button", { name: "#103" }));
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(screen.getByDisplayValue("待确认单条重判原因")).toBeTruthy();

    // Confirm leave -> switches inline detail to #103.
    confirm.mockReturnValue(true);
    fireEvent.click(screen.getByRole("button", { name: "#103" }));
    expect(await screen.findByText("int main(){return 0;}")).toBeTruthy();

    // Archived course keeps E04 history/reason readable but hides E03 rejudge forms.
    const archivedCourse: Detail = { ...reviewCourse, status: "archived", archived_at: "2026-12-14T00:00:00Z" };
    rerender(
      <div className="workspace">
        <Review course={archivedCourse} />
      </div>
    );
    expect(screen.queryByText(/整题重判/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "#101" }));
    expect(await screen.findByText(/修复测试点边界/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "重判提交 #101" })).toBeNull();
  });

  it("keeps class pass rates and full-class CSV intact under search, handles practice-only courses, and guards unsaved GradingPlan edits", async () => {
    stubMatchMedia(false);
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);

    const practiceReport = {
      class_view: true,
      trial_view: false,
      max_total: 0,
      pass_rates: { 81: 50, 82: 0 },
      exercises: [
        { id: 81, title: "超长练习题名_VeryLongPracticeExerciseHeadingWithoutBreaks", included: false, max_score: 10 },
        { id: 82, title: "第二练习题", included: false, max_score: 20 },
      ],
      rows: [
        { user_id: 1, display_name: "超长学生姓名_StudentOneWithLongDisplayName", username: "stu_long_1", total: 0, scores: { 81: 10, 82: 0 } },
        { user_id: 2, display_name: "学生二号", username: "stu_2", total: 0, scores: {} },
      ],
    };

    const csvRequests: string[] = [];
    const origCreate = URL.createObjectURL;
    const origRevoke = URL.revokeObjectURL;
    URL.createObjectURL = vi.fn(() => "blob:csv-test");
    URL.revokeObjectURL = vi.fn();
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});

    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        if (url.endsWith("/gradebook.csv")) {
          csvRequests.push(url);
          return new Response("student,81,82\nstu_long_1,10,0\nstu_2,,\n", {
            status: 200,
            headers: { "Content-Type": "text/csv; charset=utf-8" },
          });
        }
        return json(practiceReport);
      })
    );

    const detail: Detail = {
      id: 19,
      title: "计分与明细测试",
      role: "teacher",
      status: "published",
      learning_open: true,
      revision: 2,
      lessons: [],
      choices: [
        { id: 81, lesson_id: 1, title: "超长练习题名_VeryLongPracticeExerciseHeadingWithoutBreaks", prompt_md: "", type: "single_choice", options: ["A", "B"], partial_credit: false, max_score: 10, revision: 1, is_visible: true, effective_visible: true, purpose: "practice" },
        { id: 82, lesson_id: 1, title: "第二练习题", prompt_md: "", type: "single_choice", options: ["A", "B"], partial_credit: false, max_score: 20, revision: 1, is_visible: true, effective_visible: true, purpose: "practice" },
      ],
      exercises: [],
    };

    try {
      render(
        <div
          className="workspace"
          onChangeCapture={(e) => {
            (e.target as HTMLElement).closest("form:not(.choice-answer,.code-answer,.review-filter)")?.setAttribute("data-edited", "true");
          }}
        >
          <Grades course={19} staff={true} plan={{ detail, teacher: true, refresh: vi.fn() }} />
        </div>
      );

      // Desktop defaults to class matrix; practice-only shows "尚无计分作业" and "—" in total column.
      await screen.findByRole("region", { name: "全班成绩 · 各题最高有效分" });
      expect(screen.getByText("尚无计分作业，练习分数仅供参考。")).toBeTruthy();

      // Switch to individual view, filter down to 0 matches -> class pass rates and full-class CSV remain intact.
      fireEvent.click(screen.getByRole("button", { name: "逐人明细" }));
      const people = screen.getByRole("region", { name: "全班成绩 · 逐人明细" });
      expect(within(people).getAllByText("仅练习")).toHaveLength(2);
      fireEvent.change(screen.getByRole("searchbox", { name: "查找学生" }), { target: { value: "no_such_student" } });
      expect(screen.getByText(/没有匹配的学生，统计和导出仍覆盖全班/)).toBeTruthy();

      const rates = within(people).getByText("全班通过率").closest("details")!;
      fireEvent.click(rates.querySelector("summary")!);
      expect(within(rates).getByText("50%")).toBeTruthy();
      expect(within(rates).getByText("0%")).toBeTruthy();

      fireEvent.click(screen.getByRole("button", { name: "导出全班 CSV" }));
      await waitFor(() => expect(csvRequests).toEqual(["/api/v1/courses/19/gradebook.csv"]));

      // Editing GradingPlan guards switching task, refreshing grades, and switching to personal view.
      fireEvent.click(screen.getByText("计分方案"));
      fireEvent.change(screen.getByLabelText("习题满分"), { target: { value: "30" } });
      const taskSelect = screen.getByLabelText("选择习题") as HTMLSelectElement;
      fireEvent.change(taskSelect, { target: { value: "82" } });
      expect(confirm).toHaveBeenCalledTimes(1);
      expect(taskSelect.value).toBe("81");

      fireEvent.click(screen.getByRole("button", { name: "查看我的成绩" }));
      expect(confirm).toHaveBeenCalledTimes(2);
      expect(screen.getByRole("button", { name: "查看我的成绩" })).toBeTruthy();
    } finally {
      URL.createObjectURL = origCreate;
      URL.revokeObjectURL = origRevoke;
    }
  });

  it("hides teaching shortcut bar on sub-views while preserving archived notice and C11 teacher-only opening control", async () => {
    const makeCourse = (role: string, archived = false): Detail => ({
      id: 77,
      title: "视图切换权限课",
      role,
      status: archived ? "archived" : "draft",
      archived_at: archived ? "2026-12-01T00:00:00Z" : null,
      learning_open: false,
      visibility: "private",
      enrollment_mode: "manual",
      revision: 1,
      lessons: [{ id: 1, title: "准备课", content_md: "备课正文", is_visible: true, revision: 1, sort_order: 1 }],
      choices: [],
      exercises: [],
    });

    let activeDetail = makeCourse("ta", false);
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        if (url.endsWith("/me")) return json({ id: 5, username: "staff_u", display_name: "教职", global_role: "user" });
        if (url.endsWith("/courses")) return json([activeDetail]);
        if (url.endsWith("/courses/77")) return json(activeDetail);
        if (url.endsWith("/gradebook/matrix")) return json({ class_view: true, trial_view: false, max_total: 0, exercises: [], rows: [] });
        if (url.endsWith("/members")) return json([]);
        throw new Error(url);
      })
    );

    const { unmount } = render(<Classroom />);
    fireEvent.click(await screen.findByText("视图切换权限课"));
    fireEvent.click(await screen.findByRole("button",{name:"准备课"}));
    expect(await screen.findByText("备课正文")).toBeTruthy();

    // TA does not see C11 "开始授课", does see "查看学生视图" on lessons tab.
    expect(screen.queryByRole("button", { name: "开始授课" })).toBeNull();
    expect(screen.getByRole("button", { name: "查看学生视图" })).toBeTruthy();

    // Switching to grades hides lesson teaching tools and un-opened access banner.
    fireEvent.click(screen.getByRole("button", { name: "成绩簿" }));
    expect(await screen.findByText("还没有可见的习题。")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "查看学生视图" })).toBeNull();
    expect(screen.queryByText("尚未开课")).toBeNull();
    unmount();

    // Archived course for teacher still displays archived read-only notice on sub-views.
    activeDetail = makeCourse("teacher", true);
    render(<Classroom />);
    fireEvent.click(await screen.findByText("视图切换权限课"));
    fireEvent.click(await screen.findByRole("button",{name:"准备课"}));
    expect(await screen.findByText("备课正文")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "课程成员" }));
    expect(await screen.findByText("暂无课程成员。")).toBeTruthy();
    expect(screen.getAllByText("已归档").length).toBeGreaterThan(0);
  });
});
