import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { Bank, ReferenceActions } from "./Bank";
import { ProblemStudio } from "./ProblemStudio";
import { ChoiceProblem } from "./Choices";
import type { Choice } from "./api";

const ok = (data: unknown) =>
  new Response(JSON.stringify({ code: 0, data, message: "ok" }), {
    status: 200,
    headers: { "Content-Type": "application/json" },
  });

const errResp = (status: number, message: string) =>
  new Response(JSON.stringify({ code: 1, data: null, message }), {
    status,
    headers: { "Content-Type": "application/json" },
  });

beforeEach(() => {
  HTMLDialogElement.prototype.showModal ??= function () {
    this.open = true;
  };
  HTMLDialogElement.prototype.close ??= function () {
    this.open = false;
  };
  vi.stubGlobal("confirm", vi.fn(() => true));
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("Question Bank & ProblemStudio QA (cff03e4)", () => {
  it("guides ProblemStudio through steps, mobile preview toggle, manual zip upload, trial poll, and unsaved guards", async () => {
    const calls: Array<{ url: string; method: string; body?: unknown }> = [];
    let pollCount = 0;

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: string, init?: RequestInit) => {
        const method = init?.method ?? "GET";
        if (input === "/api/v1/bank/programs" && method === "POST") {
          const parsed = JSON.parse(String(init?.body));
          calls.push({ url: input, method, body: parsed });
          return ok({ id: 55, revision: 1, template_version: 1, testcase_version: 1 });
        }
        if (input === "/api/v1/exercises/55/testcases?version=1" && method === "POST") {
          calls.push({ url: input, method, body: init?.body instanceof Blob ? "zip-blob" : typeof init?.body });
          return ok({ version: 2, count: 1 });
        }
        if (input === "/api/v1/exercises/55/testcases" && method === "GET") {
          return ok([
            { id: 901, case_no: 1, is_public: false, note: "", input_bytes: 2, output_bytes: 2 },
          ]);
        }
        if (input === "/api/v1/bank/55/trials" && method === "POST") {
          const parsed = JSON.parse(String(init?.body));
          calls.push({ url: input, method, body: parsed });
          return ok({ submission_id: 777, run_id: 888 });
        }
        if (input === "/api/v1/bank/trials/777" && method === "GET") {
          pollCount++;
          if (pollCount === 1) {
            return ok({ id: 777, status: "Pending", cases: [] });
          }
          return ok({
            id: 777,
            status: "AC",
            score: 100,
            cases: [{ case_no: 1, status: "AC", time_ms: 12, memory_kb: 1024 }],
          });
        }
        return ok({});
      }),
    );

    const onClose = vi.fn();
    render(<ProblemStudio close={onClose} />);

    // Mobile edit/preview toggle switches mobile-hide cleanly between form and student preview pane.
    const previewBtn = screen.getByRole("button", { name: "学生预览" });
    const editBtn = screen.getByRole("button", { name: "编辑" });
    expect(editBtn.getAttribute("aria-pressed")).toBe("true");
    expect(previewBtn.getAttribute("aria-pressed")).toBe("false");
    fireEvent.click(previewBtn);
    expect(previewBtn.getAttribute("aria-pressed")).toBe("true");
    expect(document.querySelector(".studio-form")?.className).toContain("mobile-hide");
    expect(document.querySelector(".student-proof")?.className).not.toContain("mobile-hide");
    fireEvent.click(editBtn);

    // Fill step 0 title, prompt, and sample.
    fireEvent.change(screen.getByLabelText("题目名称"), { target: { value: "两数之和" } });
    fireEvent.change(screen.getByLabelText("题目描述"), { target: { value: "输出 $a+b$" } });
    fireEvent.change(screen.getByLabelText("样例1输入"), { target: { value: "1 2" } });
    fireEvent.change(screen.getByLabelText("样例1输出"), { target: { value: "3" } });

    // Unsaved draft guard blocks closing when confirm returns false.
    vi.mocked(confirm).mockReturnValueOnce(false);
    fireEvent.click(screen.getByRole("button", { name: "返回题库" }));
    expect(onClose).not.toHaveBeenCalled();

    // Save draft on step 0/1 with starter code distinct from reference solution.
    fireEvent.click(screen.getByRole("button", { name: /判题设置/ }));
    fireEvent.change(screen.getByLabelText("学生起始代码"), { target: { value: "# student template" } });
    fireEvent.click(screen.getByRole("button", { name: "保存草稿" }));
    await screen.findByText(/已保存到题库/);

    // Step 2: enter manual testcase and upload ZIP.
    fireEvent.click(screen.getByRole("button", { name: /测试数据/ }));
    fireEvent.change(screen.getByLabelText("测试点1输入"), { target: { value: "3 4" } });
    fireEvent.change(screen.getByLabelText("测试点1输出"), { target: { value: "7" } });
    fireEvent.click(screen.getByRole("button", { name: "保存测试集" }));
    await screen.findByText(/已保存 1 个测试点，均为隐藏且备注为空/);
    await screen.findByRole("heading", { name: "测试点 1" });

    // Dirty SavedCases form blocks step navigation until confirmed.
    fireEvent.change(screen.getByLabelText(/教学备注/), { target: { value: "未保存备注" } });
    vi.mocked(confirm).mockReturnValueOnce(false);
    fireEvent.click(screen.getByRole("button", { name: /验题/ }));
    expect(screen.getByText("判题数据")).toBeTruthy();

    // Confirming navigation moves to Step 3 (验题) and runs private trial.
    vi.mocked(confirm).mockReturnValueOnce(true);
    fireEvent.click(screen.getByRole("button", { name: /验题/ }));
    fireEvent.change(screen.getByLabelText("参考解"), {
      target: { value: "a,b=map(int,input().split());print(a+b)" },
    });
    fireEvent.click(screen.getByRole("button", { name: "运行试答" }));
    await screen.findByText(/试答 #777 · AC/, {}, { timeout: 4000 });

    // Reference solution must never be written into starter_codes.
    const saveCall = calls.find((c) => c.url === "/api/v1/bank/programs");
    expect(saveCall?.body).toMatchObject({
      title: "两数之和",
      starter_codes: { python3: "# student template" },
    });
    expect(JSON.stringify(saveCall?.body)).not.toContain("map(int,input().split())");
    expect(calls.some((c) => c.url === "/api/v1/exercises/55/testcases?version=1" && c.body === "zip-blob")).toBe(true);
    expect(calls.some((c) => c.url === "/api/v1/bank/55/trials")).toBe(true);

    // Clicking 完成出题 closes cleanly with refresh=true once trial was submitted.
    fireEvent.click(screen.getByRole("button", { name: "完成出题" }));
    expect(onClose).toHaveBeenCalledWith(true);
  });

  it("handles Bank filters, empty/error recovery, Share grants/revokes, and ChoiceStudio unsaved guard", async () => {
    const requests: Array<{ url: string; method: string; body?: unknown }> = [];
    let failOnce = true;
    const mineRow = {
      id: 12,
      type: "multiple_choice",
      title: "数据结构多选",
      mine: true,
      owner: "alice",
      bank_revision: 2,
      max_score: 10,
      ready: true,
      prompt_md: "选择线性结构",
      options: ["栈", "队列", "树"],
      correct: [0, 1],
      grants: ["bob"],
      revision: 2,
    };

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: string, init?: RequestInit) => {
        const method = init?.method ?? "GET";
        requests.push({ url: input, method, body: init?.body ? JSON.parse(String(init.body)) : undefined });
        if (input.startsWith("/api/v1/bank?") && failOnce) {
          failOnce = false;
          return errResp(503, "题库服务暂不可用");
        }
        if (input.includes("scope=shared")) {
          return ok({ total: 0, page: 1, items: [] });
        }
        if (input === "/api/v1/bank/12" && method === "GET") {
          return ok(mineRow);
        }
        if (input === "/api/v1/bank/12/grants" && method === "POST") {
          return ok(null);
        }
        return ok({ total: 1, page: 1, items: [mineRow] });
      }),
    );

    render(<Bank back={vi.fn()} />);
    await screen.findByText(/题库服务暂不可用/);
    fireEvent.click(screen.getByRole("button", { name: "重试" }));
    await screen.findByText("数据结构多选");

    // Switch to shared -> empty filtered state -> clear filters restores list.
    fireEvent.click(screen.getByRole("button", { name: "授权给我" }));
    await screen.findByText("找不到符合条件的题目");
    fireEvent.click(screen.getByRole("button", { name: "清除筛选" }));
    await screen.findByText("数据结构多选");

    // Share modal trims/lowercases username on grant and supports revoking existing grant.
    fireEvent.click(screen.getByRole("button", { name: "授权" }));
    const shareDialog = await screen.findByRole("dialog", { name: "授权引用" });
    fireEvent.change(within(shareDialog).getByLabelText("授权用户名"), { target: { value: "  CharLie " } });
    fireEvent.click(within(shareDialog).getByRole("button", { name: "授权" }));
    await within(shareDialog).findByText("charlie");
    const revokeBtns = within(shareDialog).getAllByRole("button", { name: "撤销" });
    fireEvent.click(revokeBtns[0]);
    await waitFor(() => expect(within(shareDialog).queryByText("bob")).toBeNull());
    fireEvent.click(within(shareDialog).getByRole("button", { name: "关闭" }));

    expect(requests.some((r) => r.url === "/api/v1/bank/12/grants" && JSON.stringify(r.body) === JSON.stringify({ username: "charlie", allow: true }))).toBe(true);
    expect(requests.some((r) => r.url === "/api/v1/bank/12/grants" && JSON.stringify(r.body) === JSON.stringify({ username: "bob", allow: false }))).toBe(true);

    // ChoiceStudio validates <2 answers on multi-choice and prompts on dirty close.
    fireEvent.click(screen.getByRole("button", { name: /新建题目/ }));
    fireEvent.click(screen.getByRole("button", { name: /^多选题/ }));
    fireEvent.change(screen.getByLabelText("题目名称"), { target: { value: "未完成多选" } });
    fireEvent.change(screen.getByLabelText(/题干（/), { target: { value: "测试题干" } });
    for (const k of ["A", "B", "C", "D"]) {
      fireEvent.change(screen.getByLabelText("选项 " + k), { target: { value: "内容" + k } });
    }
    fireEvent.click(screen.getByLabelText("A 为正确答案"));
    fireEvent.click(screen.getByRole("button", { name: "保存到题库" }));
    await screen.findByText("请至少选择两个正确选项。");

    vi.mocked(confirm).mockReturnValueOnce(false);
    fireEvent.click(screen.getByRole("button", { name: "关闭" }));
    expect(screen.getByText("新建多选题")).toBeTruthy();
  });

  it("renders linked ChoiceProblem visibility toggle, ReferenceActions latest check, and revoked error handling", async () => {
    const patches: unknown[] = [];
    let mode: "latest" | "revoked" = "latest";
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: string, init?: RequestInit) => {
        if (input === "/api/v1/exercises/40/visibility" && init?.method === "PATCH") {
          patches.push(JSON.parse(String(init.body)));
          return ok(null);
        }
        if (input === "/api/v1/bank/8") {
          if (mode === "revoked") return errResp(404, "资源不存在或不可访问");
          return ok({ id: 8, bank_revision: 4, title: "集合判断", ready: true });
        }
        return ok({});
      }),
    );

    const linkedChoice: Choice = {
      id: 40,
      source_id: 8,
      source_revision: 4,
      lesson_id: 18,
      type: "single_choice",
      title: "集合判断",
      prompt_md: "判断集合关系",
      options: ["A", "B"],
      partial_credit: false,
      max_score: 10,
      revision: 1,
      is_visible: false,
      effective_visible: false,
      purpose: "practice",
    };

    const refresh = vi.fn();
    render(
      <ChoiceProblem
        item={linkedChoice}
        course={3}
        courseRevision={11}
        edit
        answerable
        refresh={refresh}
      />,
    );

    expect(screen.getByText("题库 #8 · v4")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "编辑选择题" })).toBeNull();

    // Toggling visibility on linked choice sends PATCH /exercises/40/visibility.
    fireEvent.click(screen.getByRole("button", { name: "显示选择题" }));
    await waitFor(() => expect(refresh).toHaveBeenCalledTimes(1));
    expect(patches).toEqual([{ is_visible: true, course_revision: 11 }]);

    // Checking update when already at latest version reports 已是最新版本。
    fireEvent.click(screen.getByRole("button", { name: "检查更新" }));
    await screen.findByText("已是最新版本。");

    // Checking update after grant revocation shows server error without mutating.
    mode = "revoked";
    render(
      <ReferenceActions
        item={{ id: 40, source_id: 8, source_revision: 4 }}
        where={{ course: 3, lesson: 18, courseRevision: 11 }}
        refresh={refresh}
      />,
    );
    const checkButtons = screen.getAllByRole("button", { name: "检查更新" });
    fireEvent.click(checkButtons[1]);
    await screen.findByText(/无法访问原题，当前课程版本不受影响/);
    expect(refresh).toHaveBeenCalledTimes(1);
  });
});
