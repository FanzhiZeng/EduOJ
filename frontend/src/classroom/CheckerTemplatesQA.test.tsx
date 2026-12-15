import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { ProblemStudio } from "./ProblemStudio";

// QA (078a997): checker template catalog — saved-template echo, template-to-template
// switching without confirmation, locked selector while compiling, legacy API compatibility.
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

const text = "// text compare\nint main(){return 0;}";
const tokens = "// wcmp\nint main(){return 0;}";
const r4 = "// rcmp 1e-4L\nint main(){return 0;}";
const r6 = "// rcmp 1e-6L\nint main(){return 0;}";
const catalog = {
  code: text,
  templates: [
    { file: "text.cpp", label: "文本比对（默认）", code: text },
    { file: "wcmp.cpp", label: "逐词比对", code: tokens },
    { file: "rcmp4.cpp", label: "浮点误差 10⁻⁴", code: r4 },
    { file: "rcmp6.cpp", label: "浮点误差 10⁻⁶", code: r6 },
  ],
};
const source = () => (screen.getByLabelText("Checker 源码") as HTMLTextAreaElement).value;
const select = () => screen.getByLabelText("比对模板") as HTMLSelectElement;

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

describe("Checker template catalog QA (078a997)", () => {
  it("echoes a saved non-default template by label, treats it as verified and saves source bytes without recompiling", async () => {
    const puts: Record<string, unknown>[] = [];
    const builds: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (path: string, init?: RequestInit) => {
        if (path === "/api/v1/checker/template") return ok(catalog);
        if (path.startsWith("/api/v1/checker/builds")) {
          builds.push(path);
          return ok({ id: 1 });
        }
        if (path === "/api/v1/bank/21/program" && init?.method === "PUT") {
          puts.push(JSON.parse(String(init.body)));
          return ok({ id: 21, revision: 2, template_version: 1, testcase_version: 1 });
        }
        return ok({});
      }),
    );
    render(
      <ProblemStudio
        existing={{
          id: 21,
          lesson_id: 0,
          title: "浮点题",
          prompt_md: "输出面积",
          time_limit_ms: 1000,
          memory_limit_mb: 256,
          max_score: 100,
          revision: 1,
          template_version: 1,
          testcase_version: 1,
          case_count: 1,
          languages: ["cpp"],
          starter_codes: {},
          samples: [],
          checker_code: r4,
        }}
        close={vi.fn()}
      />,
    );
    fireEvent.click(screen.getByRole("button", { name: "Checker" }));
    await waitFor(() => expect(source()).toBe(r4));
    await waitFor(() => expect(select().value).toBe("rcmp4.cpp"));
    expect(screen.getByText("rcmp4.cpp")).toBeTruthy();
    expect(screen.getByText("已验证")).toBeTruthy();
    expect(screen.getByText(/每一项的绝对误差或相对误差满足所选精度即可/)).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "验题" }));
    expect(screen.getByText("浮点误差 10⁻⁴")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /题面与样例/ }));
    fireEvent.change(screen.getByLabelText("题目名称"), { target: { value: "浮点题 v2" } });
    fireEvent.click(screen.getByRole("button", { name: "保存修改" }));
    await screen.findByText(/已保存到题库/);
    expect(builds).toHaveLength(0);
    expect(puts).toHaveLength(1);
    expect(puts[0]).toMatchObject({ title: "浮点题 v2", checker_code: r4 });
    expect(JSON.stringify(puts[0])).not.toContain("rcmp4.cpp");
  });

  it("switches between templates without confirmation, locks the selector while compiling, and returns to default without a build", async () => {
    const saved: Record<string, unknown>[] = [];
    let posts = 0;
    let done = false;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (path: string, init?: RequestInit) => {
        if (path === "/api/v1/checker/template") return ok(catalog);
        if (path === "/api/v1/checker/builds" && init?.method === "POST") {
          posts++;
          return ok({ id: 33 });
        }
        if (path === "/api/v1/checker/builds/33") return ok(done ? { status: "OK", message: "" } : { status: "Compiling", message: "" });
        if (path === "/api/v1/bank/programs") {
          saved.push(JSON.parse(String(init?.body)));
          return ok({ id: 3, revision: 1, template_version: 1, testcase_version: 1 });
        }
        return ok({});
      }),
    );
    render(<ProblemStudio close={vi.fn()} />);
    fireEvent.change(screen.getByLabelText("题目名称"), { target: { value: "模板切换" } });
    fireEvent.change(screen.getByLabelText("题目描述"), { target: { value: "逐词输出" } });
    fireEvent.click(screen.getByRole("button", { name: "Checker" }));
    await waitFor(() => expect(source()).toBe(text));
    expect(select().value).toBe("text.cpp");

    fireEvent.change(select(), { target: { value: "wcmp.cpp" } });
    await waitFor(() => expect(source()).toBe(tokens));
    fireEvent.change(select(), { target: { value: "rcmp6.cpp" } });
    await waitFor(() => expect(source()).toBe(r6));
    fireEvent.change(select(), { target: { value: "wcmp.cpp" } });
    await waitFor(() => expect(source()).toBe(tokens));
    expect(vi.mocked(confirm)).not.toHaveBeenCalled();
    expect(screen.getByText("修改后需编译")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "编译" }));
    await screen.findByText("编译中…");
    expect(select().disabled).toBe(true);
    done = true;
    await screen.findByText("编译通过", {}, { timeout: 3000 });
    expect(select().disabled).toBe(false);

    fireEvent.change(select(), { target: { value: "text.cpp" } });
    await waitFor(() => expect(source()).toBe(text));
    expect(vi.mocked(confirm)).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "保存草稿" }));
    await screen.findByText(/已保存到题库/);
    expect(posts).toBe(1);
    expect(saved[0].checker_code).toBe(text);
  });

  it("hides the template selector for a legacy template response that only carries code", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (path: string) => (path === "/api/v1/checker/template" ? ok({ code: text }) : ok({}))),
    );
    render(<ProblemStudio close={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Checker" }));
    await waitFor(() => expect(source()).toBe(text));
    expect(screen.queryByLabelText("比对模板")).toBeNull();
    expect(screen.getByText("checker.cpp")).toBeTruthy();
  });
});
