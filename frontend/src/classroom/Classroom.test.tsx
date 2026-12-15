import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Classroom } from "./Classroom";
import { logout } from "./api";
import "./test-editor-layout";

function jsonResp(data: unknown, status = 200, code = status < 400 ? 0 : 1, message = status < 400 ? "ok" : "error"): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: vi.fn().mockResolvedValue({ code, message, data }),
  } as unknown as Response;
}

describe("Classroom", () => {
  const originalFetch = globalThis.fetch;
  let fetchMock: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
  });

  afterEach(async () => {
    cleanup();
    fetchMock.mockResolvedValueOnce(jsonResp(null, 200));
    await logout().catch(() => {});
    vi.unstubAllGlobals();
    globalThis.fetch = originalFetch;
  });

  it("shows login form on unauthenticated 401 boot without error banner and logs out cleanly", async () => {
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
      if (url === "/api/v1/me" && !(init?.headers as Record<string, string>)?.Authorization) {
        return jsonResp(null, 401, 1, "请登录");
      }
      if (url === "/api/v1/auth/refresh") {
        return jsonResp(null, 401, 1, "请重新登录");
      }
      if (url === "/api/v1/auth/login") {
        return jsonResp({ access_token: "jwt-1", expires_in: 1800 });
      }
      if (url === "/api/v1/me") {
        return jsonResp({ id: 2, username: "student1", display_name: "演示学生", global_role: "user" });
      }
      if (url === "/api/v1/courses") {
        return jsonResp([{ id: 10, title: "Python 语言入门", status: "published", role: "student" }]);
      }
      if (url === "/api/v1/auth/logout") {
        return jsonResp(null);
      }
      return jsonResp(null, 404, 1, "not found");
    });

    render(<Classroom />);
    await waitFor(() => expect(screen.getByRole("heading", { name: "登录 EduOJ" })).toBeTruthy());
    expect(screen.queryByRole("alert")).toBeNull();

    fireEvent.change(screen.getByLabelText("用户名或邮箱"), { target: { value: "student1" } });
    fireEvent.change(screen.getByLabelText("密码"), { target: { value: "pass12345" } });
    fireEvent.click(screen.getByRole("button", { name: "登录" }));

    await waitFor(() => expect(screen.getByText("Python 语言入门")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "账号菜单" }));
    expect(screen.getByText("演示学生")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "退出" }));
    await waitFor(() => expect(screen.getByRole("heading", { name: "登录 EduOJ" })).toBeTruthy());
  });

  it("starts the next new lesson with empty fields and draft visibility", async () => {
    const course = { id: 1, title: "示例课", status: "published", role: "teacher" };
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
      if (url === "/api/v1/me") return jsonResp({ id: 1, display_name: "教师", global_role: "user" });
      if (url === "/api/v1/courses") return jsonResp([course]);
      if (url === "/api/v1/courses/1") return jsonResp({ ...course, lessons: [], exercises: [] });
      if (url === "/api/v1/courses/1/lessons" && init?.method === "POST") return jsonResp({ id: 5, revision: 1 }, 201);
      return jsonResp(null, 404, 1, "not found");
    });
    render(<Classroom />);
    fireEvent.click(await screen.findByText("示例课"));
    const add = () => screen.findByRole("button", { name: "直接新增课时" });
    fireEvent.click(await add());
    fireEvent.change(screen.getByLabelText("课时标题"), { target: { value: "第一节" } });
    fireEvent.change(screen.getByLabelText("Markdown 正文"), { target: { value: "课堂练习" } });
    fireEvent.click(screen.getByRole("checkbox", { name: "课时可见" }));
    fireEvent.click(screen.getByRole("button", { name: "保存课时" }));
    fireEvent.click(await add());
    expect((screen.getByLabelText("课时标题") as HTMLInputElement).value).toBe("");
    expect((screen.getByLabelText("Markdown 正文") as HTMLTextAreaElement).value).toBe("");
    expect((screen.getByRole("checkbox", { name: "课时可见" }) as HTMLInputElement).checked).toBe(false);
  });

  it("preserves teacher editor and displays 409 conflict message on stale lesson revision", async () => {
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
      if (url === "/api/v1/me") {
        return jsonResp({ id: 1, username: "teacher", display_name: "课程教师", global_role: "user" });
      }
      if (url === "/api/v1/courses") {
        return jsonResp([{ id: 1, title: "EduOJ 使用教学", status: "published", role: "teacher" }]);
      }
      if (url === "/api/v1/courses/1") {
        return jsonResp({
          id: 1,
          title: "EduOJ 使用教学",
          status: "published",
          role: "teacher",
          lessons: [{ id: 11, title: "第 1 节", content_md: "# 第 1 节\n原始内容", is_visible: true, revision: 2 }],
          exercises: [],
        });
      }
      if (url === "/api/v1/courses/1/lessons/11" && init?.method === "PUT") {
        const sent = JSON.parse(String(init.body));
        expect(sent.revision).toBe(2);
        return jsonResp(null, 409, 1, "课时已变更，请刷新后核对再保存");
      }
      return jsonResp(null, 404, 1, "not found");
    });

    render(<Classroom />);
    await waitFor(() => expect(screen.getByText("EduOJ 使用教学")).toBeTruthy());
    fireEvent.click(screen.getByText("EduOJ 使用教学"));

    await waitFor(() => expect(screen.getByRole("button", { name: "编辑课时" })).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "编辑课时" }));

    const textarea = screen.getByLabelText("Markdown 正文") as HTMLTextAreaElement;
    fireEvent.change(textarea, { target: { value: "# 第 1 节\n教师未保存草稿" } });
    fireEvent.click(screen.getByRole("button", { name: "保存课时" }));

    await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("课时已变更"));
    // Editor stays open with unsaved draft preserved so teacher does not lose work.
    expect((screen.getByLabelText("Markdown 正文") as HTMLTextAreaElement).value).toContain("教师未保存草稿");
  });

  it("strips raw HTML in Markdown, submits Python code, polls until AC, and shows only case measurements", async () => {
    let pollCount = 0;
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
      if (url === "/api/v1/me") {
        return jsonResp({ id: 2, username: "student1", display_name: "学生", global_role: "user" });
      }
      if (url === "/api/v1/courses") {
        return jsonResp([{ id: 2, title: "Python 语言入门", status: "published", role: "student" }]);
      }
      if (url === "/api/v1/courses/2") {
        return jsonResp({
          id: 2,
          title: "Python 语言入门",
          status: "published",
          role: "student",
          lessons: [{ id: 21, title: "输入与输出", content_md: "# 输入与输出\n正文<script>window.__xss=1</script>", is_visible: true, revision: 1 }],
          exercises: [{
            id: 31,
            lesson_id: 21,
            title: "两数之和",
            prompt_md: "计算两数之和<img src=x onerror=alert(1)>",
            time_limit_ms: 1000,
            memory_limit_mb: 128,
            samples: [{ input: "2\n3", output: "5" }],
          }],
        });
      }
      if (url === "/api/v1/exercises/31/submissions" && init?.method === "POST") {
        return jsonResp({ submission_id: 99, run_id: 101 }, 201);
      }
      if (url === "/api/v1/submissions/99") {
        pollCount += 1;
        if (pollCount === 1) {
          return jsonResp({ id: 99, status: "Judging", score: null, judge_node: "vm2", cases: [] });
        }
        return jsonResp({
          id: 99,
          status: "AC",
          score: 100,
          judge_node: "vm2",
          cases: [
            { case_no: 1, status: "AC", time_ms: 12, memory_kb: 9000 },
            { case_no: 2, status: "AC", time_ms: 14, memory_kb: 9100 },
          ],
        });
      }
      return jsonResp(null, 404, 1, "not found");
    });

    const { container } = render(<Classroom />);
    await waitFor(() => expect(screen.getByText("Python 语言入门")).toBeTruthy());
    fireEvent.click(screen.getByText("Python 语言入门"));

    await waitFor(() => expect(screen.getByText("两数之和")).toBeTruthy());
    // Verify skipHtml stripped injected <script> and <img> tags.
    expect(container.querySelector("script")).toBeNull();
    expect(container.querySelector("img")).toBeNull();

    const {EditorView}=await import("@codemirror/view");
    const view=EditorView.findFromDOM(await screen.findByLabelText("Python 3 代码"))!;
    view.dispatch({changes:{from:0,to:view.state.doc.length,insert:"print(int(input()) + int(input()))"}});
    fireEvent.click(screen.getByRole("button", { name: "提交判题" }));

    await waitFor(() => expect(screen.getByText(/提交 #99/)).toBeTruthy());
    await waitFor(() => expect(screen.getByText(/100 分/)).toBeTruthy(), { timeout: 3000 });
    expect(screen.getByText(/测试点 1/)).toBeTruthy();
    expect(screen.getByText(/测试点 2/)).toBeTruthy();
    expect(pollCount).toBe(2);
  });
});
