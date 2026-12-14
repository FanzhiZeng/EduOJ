import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { ProblemStudio } from "./ProblemStudio";

vi.mock("./CheckerEditor", () => ({
  default: ({ value, onChange }: { value: string; onChange: (v: string) => void }) => (
    <textarea aria-label="Checker 源码" value={value} onChange={(e) => onChange(e.target.value)} />
  ),
}));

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

const defaultCode = "// default text compare\nint main(){return 0;}";
const customCode = '#include "testlib.h"\nint main(){return 0;}';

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

describe("Checker UI, polling, stale-compile, and error recovery QA (bc29ff1)", () => {
  it("tracks Pending -> Compiling -> OK polling, blocks save while compiling, and updates 验题 checklist", async () => {
    let pollStep = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (path: string, init?: RequestInit) => {
        if (path === "/api/v1/checker/template") return ok({ code: defaultCode });
        if (path === "/api/v1/checker/builds" && init?.method === "POST") return ok({ id: 91 });
        if (path === "/api/v1/checker/builds/91") {
          pollStep++;
          if (pollStep === 1) return ok({ status: "Compiling", message: "" });
          return ok({ status: "OK", message: "" });
        }
        return ok({});
      }),
    );

    render(<ProblemStudio close={vi.fn()} />);
    fireEvent.change(screen.getByLabelText("题目名称"), { target: { value: "多解求和" } });
    fireEvent.change(screen.getByLabelText("题目描述"), { target: { value: "输出任意和为 n 的两数" } });

    fireEvent.click(screen.getByRole("button", { name: "Checker" }));
    await waitFor(() => expect((screen.getByLabelText("Checker 源码") as HTMLTextAreaElement).value).toBe(defaultCode));
    expect(screen.getByText("默认文本比对")).toBeTruthy();

    fireEvent.change(screen.getByLabelText("Checker 源码"), { target: { value: customCode } });
    expect(screen.getByText("修改后需编译")).toBeTruthy();

    // Verify 验题 checklist reflects 待编译 before compile.
    fireEvent.click(screen.getByRole("button", { name: /验题/ }));
    expect(screen.getByText("待编译")).toBeTruthy();

    // Start compile: save button is disabled while busy, then finishes OK.
    fireEvent.click(screen.getByRole("button", { name: "Checker" }));
    fireEvent.click(screen.getByRole("button", { name: "编译" }));
    await screen.findByText("编译中…", { selector: "span[role='status']" });
    expect(screen.getByRole("button", { name: "保存草稿" }).hasAttribute("disabled")).toBe(true);

    await screen.findByText("编译通过", {}, { timeout: 3000 });
    expect(screen.getByRole("button", { name: "保存草稿" }).hasAttribute("disabled")).toBe(false);

    // 验题 checklist now reflects 自定义.
    fireEvent.click(screen.getByRole("button", { name: /验题/ }));
    expect(screen.getByText("自定义")).toBeTruthy();
  });

  it("preserves existing custom checker when editing title only and respects cancel on 恢复默认", async () => {
    const putBodies: unknown[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (path: string, init?: RequestInit) => {
        if (path === "/api/v1/checker/template") return ok({ code: defaultCode });
        if (path === "/api/v1/bank/15/program" && init?.method === "PUT") {
          putBodies.push(JSON.parse(String(init.body)));
          return ok({ id: 15, revision: 2, template_version: 1, testcase_version: 2 });
        }
        return ok({});
      }),
    );

    render(
      <ProblemStudio
        existing={{
          id: 15,
          lesson_id: 0,
          title: "已有自定义题",
          prompt_md: "原题面",
          time_limit_ms: 1000,
          memory_limit_mb: 256,
          max_score: 100,
          revision: 1,
          template_version: 1,
          testcase_version: 2,
          case_count: 1,
          languages: ["python3"],
          starter_codes: {},
          samples: [],
          checker_code: customCode,
        }}
        close={vi.fn()}
      />,
    );

    // Cancel on 恢复默认 leaves custom code untouched.
    fireEvent.click(screen.getByRole("button", { name: "Checker" }));
    await waitFor(() => expect((screen.getByLabelText("Checker 源码") as HTMLTextAreaElement).value).toBe(customCode));
    expect(screen.getByText("已验证")).toBeTruthy();
    vi.mocked(confirm).mockReturnValueOnce(false);
    fireEvent.click(screen.getByRole("button", { name: "恢复默认" }));
    expect((screen.getByLabelText("Checker 源码") as HTMLTextAreaElement).value).toBe(customCode);

    // Edit title on step 0 and save without recompiling custom checker.
    fireEvent.click(screen.getByRole("button", { name: /题面与样例/ }));
    fireEvent.change(screen.getByLabelText("题目名称"), { target: { value: "已有自定义题 v2" } });
    fireEvent.click(screen.getByRole("button", { name: "保存修改" }));
    await screen.findByText(/已保存到题库/);
    expect(putBodies).toHaveLength(1);
    expect(putBodies[0]).toMatchObject({ title: "已有自定义题 v2", checker_code: customCode });
  });

  it("handles template load failure retry, >64 KiB byte guard, and 409 busy build error", async () => {
    let failTemplate = true;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (path: string, init?: RequestInit) => {
        if (path === "/api/v1/checker/template") {
          if (failTemplate) {
            failTemplate = false;
            return errResp(503, "模板服务暂不可用");
          }
          return ok({ code: defaultCode });
        }
        if (path === "/api/v1/checker/builds" && init?.method === "POST") {
          return errResp(409, "已有 Checker 正在编译，请稍后再试");
        }
        return ok({});
      }),
    );

    render(<ProblemStudio close={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Checker" }));
    await screen.findByText(/模板服务暂不可用/);
    fireEvent.click(screen.getByRole("button", { name: "重新加载模板" }));
    await waitFor(() => expect((screen.getByLabelText("Checker 源码") as HTMLTextAreaElement).value).toBe(defaultCode));

    // Oversized >64 KiB code disables compile and shows alert.
    fireEvent.change(screen.getByLabelText("Checker 源码"), { target: { value: "x".repeat(65537) } });
    expect(screen.getByText("代码超过 64 KiB。")).toBeTruthy();
    expect(screen.getByRole("button", { name: "编译" }).hasAttribute("disabled")).toBe(true);

    // Valid custom code hitting 409 shows conflict alert cleanly.
    fireEvent.change(screen.getByLabelText("Checker 源码"), { target: { value: customCode } });
    fireEvent.click(screen.getByRole("button", { name: "编译" }));
    await waitFor(() => expect(screen.getByText(/已有 Checker 正在编译/)).toBeTruthy());
  });
});
