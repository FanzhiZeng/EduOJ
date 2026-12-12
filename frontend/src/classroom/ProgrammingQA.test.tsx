import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { EditorView } from "@codemirror/view";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Programming } from "./Programming";
import { Classroom } from "./Classroom";
import { forgetSession, type Detail } from "./api";
import "./test-editor-layout";

function jsonResponse(data: unknown, status = 200, code = 0, message = "ok") {
  return new Response(JSON.stringify({ code, message, data }), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("Programming multi-language templates, CE display, and recovery", () => {
  const fetchMock = vi.fn();

  beforeEach(() => {
    forgetSession();
    localStorage.clear();
    fetchMock.mockReset();
    vi.stubGlobal("fetch", fetchMock);
  });

  afterEach(() => {
    cleanup();
    localStorage.clear();
    vi.unstubAllGlobals();
  });

  it("saves allowed languages and per-language starter codes and blocks empty language selection", async () => {
    let putBody: Record<string, unknown> | undefined;
    const refresh = vi.fn();
    fetchMock.mockImplementation((input: string, init?: RequestInit) => {
      if (input === "/api/v1/exercises/22/templates" && init?.method === "PUT") {
        putBody = JSON.parse(String(init.body));
        return Promise.resolve(jsonResponse({ template_version: 2 }));
      }
      throw new Error(`unexpected request: ${init?.method ?? "GET"} ${input}`);
    });

    const exercise: Detail["exercises"][number] = {
      id: 22,
      lesson_id: 1,
      title: "求和",
      prompt_md: "",
      samples: [],
      time_limit_ms: 1000,
      memory_limit_mb: 128,
      languages: ["python3", "c"],
      template_version: 1,
      starter_codes: { python3: "# py" },
    };

    render(<Programming exercise={exercise} user={1} canEdit={true} archived={false} refresh={refresh} onSent={() => {}} />);

    fireEvent.click(screen.getByText("设置语言与起始代码"));
    const pyBox = screen.getByLabelText("Python 3") as HTMLInputElement;
    const cBox = screen.getByLabelText("C17") as HTMLInputElement;
    const saveBtn = screen.getByRole("button", { name: "保存语言与模板" }) as HTMLButtonElement;

    // Unchecking all enabled languages disables save.
    fireEvent.click(pyBox);
    fireEvent.click(cBox);
    expect(saveBtn.disabled).toBe(true);

    // Enable C17 + C++17 and customize C17 starter code.
    fireEvent.click(cBox);
    fireEvent.click(screen.getByLabelText("C++17"));
    expect(saveBtn.disabled).toBe(false);

    fireEvent.change(screen.getByLabelText("模板语言"), { target: { value: "c" } });
    fireEvent.change(screen.getByLabelText("起始代码"), { target: { value: "/* custom C17 */" } });
    fireEvent.click(saveBtn);

    await waitFor(() => expect(refresh).toHaveBeenCalledTimes(1));
    expect(putBody?.template_version).toBe(1);
    expect(putBody?.languages).toEqual(["c", "cpp"]);
    expect((putBody?.starter_codes as Record<string, string>)?.c).toBe("/* custom C17 */");
  });

  it("blocks whitespace submission, handles 409 template conflict, and renders CE diagnostic in Classroom", async () => {
    const exercise: Detail["exercises"][number] = {
      id: 30,
      lesson_id: 2,
      title: "C++ 求和",
      prompt_md: "计算 $a+b$",
      samples: [],
      time_limit_ms: 1000,
      memory_limit_mb: 128,
      languages: ["cpp"],
      template_version: 4,
      starter_codes: { cpp: "   " },
    };

    const onSent = vi.fn(), refresh = vi.fn();
    render(<Programming exercise={exercise} user={9} canEdit={false} archived={false} refresh={refresh} onSent={onSent} />);
    fireEvent.click(screen.getByRole("button", { name: "提交判题" }));
    expect((await screen.findByRole("alert")).textContent).toContain("请输入代码");
    expect(fetchMock).not.toHaveBeenCalled();

    // Enter code and simulate 409 conflict from server.
    const view = EditorView.findFromDOM(screen.getByLabelText("C++17 代码"))!;
    act(() => view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: "int main(){" } }));
    fetchMock.mockResolvedValueOnce(jsonResponse(null, 409, 1, "题目模板已更新，请刷新后确认草稿再提交"));

    fireEvent.click(screen.getByRole("button", { name: "提交判题" }));
    expect((await screen.findByRole("alert")).textContent).toContain("题目模板已更新");
    expect(onSent).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "刷新题目" }));
    expect(refresh).toHaveBeenCalledOnce();
    expect(localStorage.getItem("eduoj:draft:9:30:cpp")).toBe("int main(){");

    // Render full Classroom flow and verify CE diagnostic & 0 score display with empty cases.
    cleanup();
    fetchMock.mockReset();
    fetchMock.mockImplementation((input: string, init?: RequestInit) => {
      if (input === "/api/v1/me") {
        return Promise.resolve(jsonResponse({ id: 9, username: "stu", display_name: "学生", global_role: "user" }));
      }
      if (input === "/api/v1/courses") {
        return Promise.resolve(jsonResponse([{ id: 2, title: "编程课", status: "published", role: "student" }]));
      }
      if (input === "/api/v1/courses/2") {
        return Promise.resolve(
          jsonResponse({
            id: 2,
            title: "编程课",
            status: "published",
            role: "student",
            lessons: [{ id: 2, title: "第一课", content_md: "# 课", revision: 1, is_published: true }],
            exercises: [{ ...exercise, starter_codes: { cpp: "broken code" } }],
          }),
        );
      }
      if (input === "/api/v1/exercises/30/submissions" && init?.method === "POST") {
        return Promise.resolve(jsonResponse({ submission_id: 77, run_id: 88 }, 201));
      }
      if (input === "/api/v1/submissions/77") {
        return Promise.resolve(
          jsonResponse({
            id: 77,
            status: "CE",
            score: 0,
            judge_node: "vm2",
            compile_output: "main.cpp:1:1: error: 'broken' does not name a type",
            cases: [],
          }),
        );
      }
      throw new Error(`unexpected request: ${init?.method ?? "GET"} ${input}`);
    });

    render(<Classroom />);
    fireEvent.click(await screen.findByRole("button", { name: /编程课/ }));
    const submitBtn = await screen.findByRole("button", { name: "提交判题" });
    fireEvent.click(submitBtn);

    expect(await screen.findByText(/提交 #77/)).toBeTruthy();
    expect(await screen.findByText(/CE · 0 分/)).toBeTruthy();
    expect(screen.getByText("main.cpp:1:1: error: 'broken' does not name a type")).toBeTruthy();
    expect(screen.queryByText(/测试点 1/)).toBeNull();
  });
});
