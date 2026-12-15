import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Classroom } from "./Classroom";
import { FileLesson } from "./Courseware";
import { forgetSession } from "./api";

function jsonResponse(data: unknown, status = 200, code = 0, message = "ok") {
  return new Response(JSON.stringify({ code, message, data }), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("M2b roles, admin panel, and courseware recovery", () => {
  const fetchMock = vi.fn();

  beforeEach(() => {
    forgetSession();
    fetchMock.mockReset();
    vi.stubGlobal("fetch", fetchMock);
  });

  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it("teacher sees chapter/lesson editing and member management; TA sees the roster and can only add students", async () => {
    const courseDetail = (role: "teacher" | "ta") => ({
      id: 10,
      title: "数据结构",
      status: "draft",
      role,
      visibility: "public",
      description: "课程简介",
      invite_required: false,
      chapters: [{ id: 1, title: "第一章", sort_order: 1 }],
      lessons: [
        {
          id: 21,
          title: "复杂度分析",
          content_md: "# 复杂度",
          revision: 1,
          is_visible: false,
          content_type: "markdown",
          chapter_id: 1,
        },
      ],
      exercises: [],
    });

    const teacherMemberList = [
      { id: 2, username: "prof", display_name: "张老师", role: "teacher" },
    ];
    let memberPutCalled = false;

    fetchMock.mockImplementation((input: string, init?: RequestInit) => {
      if (input === "/api/v1/me") {
        return Promise.resolve(jsonResponse({ id: 2, username: "prof", display_name: "张老师", global_role: "user" }));
      }
      if (input === "/api/v1/courses") {
        return Promise.resolve(jsonResponse([{ id: 10, title: "数据结构", status: "draft", role: "teacher" }]));
      }
      if (input === "/api/v1/courses/10" && (!init?.method || init.method === "GET")) {
        return Promise.resolve(jsonResponse(courseDetail("teacher")));
      }
      if (input === "/api/v1/courses/10/members" && init?.method === "GET") {
        return Promise.resolve(jsonResponse(teacherMemberList));
      }
      if (input === "/api/v1/courses/10/members" && init?.method === "PUT") {
        memberPutCalled = true;
        teacherMemberList.push({ id: 3, username: "ta_user", display_name: "助教甲", role: "ta" });
        return Promise.resolve(jsonResponse(null));
      }
      throw new Error(`unexpected request: ${init?.method ?? "GET"} ${input}`);
    });

    render(<Classroom />);
    fireEvent.click(await screen.findByRole("button", { name: /数据结构/ }));

    expect(await screen.findByRole("button", { name: "开始授课" })).toBeTruthy();
    expect(screen.getByText(/不会自动显示隐藏内容/)).toBeTruthy();
    expect(screen.getByText("添加章节")).toBeTruthy();
    expect(screen.getByRole("button", { name: "在本章新增课时" })).toBeTruthy();
    const manageTab = screen.getByRole("button", { name: "课程成员" });
    fireEvent.click(manageTab);

    expect(await screen.findByText("张老师")).toBeTruthy();
    expect(screen.getByRole("button", { name: "课程内容" }).getAttribute("aria-current")).toBeNull();
    fireEvent.change(screen.getByLabelText("用户名或邮箱"), { target: { value: "ta_user" } });
    fireEvent.change(screen.getByLabelText("课程角色"), { target: { value: "ta" } });
    fireEvent.click(screen.getByRole("button", { name: "添加或更新成员" }));

    await waitFor(() => expect(memberPutCalled).toBe(true));
    expect(await screen.findByText("助教甲")).toBeTruthy();

    // Re-render as TA and verify boundaries.
    cleanup();
    forgetSession();
    fetchMock.mockReset();
    fetchMock.mockImplementation((input: string) => {
      if (input === "/api/v1/me") {
        return Promise.resolve(jsonResponse({ id: 3, username: "ta_user", display_name: "助教甲", global_role: "user" }));
      }
      if (input === "/api/v1/courses") {
        return Promise.resolve(jsonResponse([{ id: 10, title: "数据结构", status: "draft", role: "ta" }]));
      }
      if (input === "/api/v1/courses/10") {
        return Promise.resolve(jsonResponse(courseDetail("ta")));
      }
      if(input.endsWith("/members"))return Promise.resolve(jsonResponse(teacherMemberList));
      if(input.endsWith("/students"))return Promise.resolve(jsonResponse({added:false}));
      throw new Error(`unexpected TA request: ${input}`);
    });

    render(<Classroom />);
    fireEvent.click(await screen.findByRole("button", { name: /数据结构/ }));

    expect(await screen.findByRole("button", { name: "在本章新增课时" })).toBeTruthy();
    expect(screen.getByText("添加章节")).toBeTruthy();
    expect(screen.getByRole("button", { name: "编辑课时" })).toBeTruthy();
    expect(screen.queryByRole("button",{name:"开始授课"})).toBeNull();
    fireEvent.click(screen.getByRole("button", {name:"课程成员"}));
    expect(await screen.findByText("张老师")).toBeTruthy();
    fireEvent.click(screen.getByRole("button",{name:"选课与展示"}));
    expect(screen.getByRole("button",{name:"保存设置"})).toBeTruthy();
    fireEvent.click(screen.getByRole("button",{name:"课程成员"}));
    await screen.findByText("张老师");
    expect(screen.queryByLabelText("课程角色")).toBeNull();
    fireEvent.change(screen.getByLabelText("用户名或邮箱"),{target:{value:"prof"}});
    fireEvent.click(screen.getByRole("button",{name:"添加学生"}));
    expect(await screen.findByText(/角色未改变/)).toBeTruthy();
    expect(JSON.parse(fetchMock.mock.calls.find(([path])=>path.endsWith("/students"))![1].body)).toEqual({login:"prof"});
    expect(screen.queryByRole("button",{name:"移除"})).toBeNull();
    for(const name of ["添加或更新成员","归档课程","删除课程"]){
      expect(screen.queryByRole("button",{name})).toBeNull();
    }
    expect(fetchMock.mock.calls.some(([url,init])=>String(url).endsWith("/members")&&init.method!=="GET")).toBe(false);
  });

  it("student hides staff tools while anonymous guest sees free preview and blocks locked lessons", async () => {
    const publicDetail = (role: "student" | "guest") => ({
      id: 1,
      title: "EduOJ 使用教学",
      status: "published",
      role,
      visibility: "public",
      invite_required: false,
      chapters: [{ id: 1, title: "课件阅读与下载", sort_order: 0 }],
      lessons: [
        {
          id: 4,
          title: "阅读 Word 课件",
          content_md: role === "student" ? "" : null,
          revision: 1,
          is_visible: true,
          content_type: "docx",
          chapter_id: 1,
          is_free_preview: false,
          asset_id: role === "student" ? 1 : null,
          filename: role === "student" ? "Word阅读练习.docx" : null,
        },
        {
          id: 5,
          title: "翻阅 PDF 幻灯片",
          content_md: "",
          revision: 1,
          is_visible: true,
          content_type: "slide_pdf",
          chapter_id: 1,
          is_free_preview: true,
          asset_id: 2,
          filename: "PDF翻页练习.pdf",
        },
      ],
      exercises: [],
    });

    // Student perspective
    fetchMock.mockImplementation((input: string) => {
      if (input === "/api/v1/me") {
        return Promise.resolve(jsonResponse({ id: 5, username: "stu1", display_name: "学生甲", global_role: "user" }));
      }
      if (input === "/api/v1/courses") {
        return Promise.resolve(jsonResponse([{ id: 1, title: "EduOJ 使用教学", status: "published", role: "student" }]));
      }
      if (input === "/api/v1/courses/1") {
        return Promise.resolve(jsonResponse(publicDetail("student")));
      }
      throw new Error(`unexpected student request: ${input}`);
    });

    render(<Classroom />);
    fireEvent.click(await screen.findByRole("button", { name: /EduOJ 使用教学/ }));

    expect(await screen.findByText("Word阅读练习.docx")).toBeTruthy();
    expect(screen.queryByText("PDF翻页练习.pdf")).toBeNull();
    fireEvent.click(screen.getByRole("button", {name:"翻阅 PDF 幻灯片"}));
    expect(await screen.findByText("PDF翻页练习.pdf")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /新增课时/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "课程成员" })).toBeNull();
    expect(screen.queryByText("添加章节")).toBeNull();

    // Anonymous guest perspective
    cleanup();
    forgetSession();
    fetchMock.mockReset();
    fetchMock.mockImplementation((input: string) => {
      if (input === "/api/v1/me" || input === "/api/v1/auth/refresh") {
        return Promise.resolve(jsonResponse(null, 401, 1, "请登录"));
      }
      if (input === "/api/v1/courses") {
        return Promise.resolve(jsonResponse([{ id: 1, title: "EduOJ 使用教学", status: "published", role: "guest" }]));
      }
      if (input === "/api/v1/courses/1") {
        return Promise.resolve(jsonResponse(publicDetail("guest")));
      }
      throw new Error(`unexpected guest request: ${input}`);
    });

    render(<Classroom />);
    fireEvent.click(await screen.findByRole("button", { name: "浏览公开课程" }));
    fireEvent.click(await screen.findByRole("button", { name: /EduOJ 使用教学/ }));

    expect(await screen.findByText("加入课程后可阅读。")).toBeTruthy();
    expect(screen.queryByText("Word阅读练习.docx")).toBeNull();
    fireEvent.click(screen.getByRole("button", {name:"翻阅 PDF 幻灯片"}));
    expect(await screen.findByText("PDF翻页练习.pdf")).toBeTruthy();
    expect(screen.queryByText("Word阅读练习.docx")).toBeNull();
    fireEvent.click(screen.getByRole("link",{name:"EduOJ"}));
    expect(await screen.findByRole("heading",{name:"公开课程"})).toBeTruthy();
    expect(screen.queryByRole("heading",{name:"登录 EduOJ"})).toBeNull();
  });

  it("recovers cleanly when FileLesson content fetch fails and renders sandboxed iframe on retry", async () => {
    let attempt = 0;
    fetchMock.mockImplementation((input: string) => {
      if (input === "/api/v1/lessons/7/asset?asset_id=99") {
        attempt++;
        if (attempt === 1) {
          return Promise.resolve(jsonResponse(null, 403, 1, "当前账号无法读取该课件"));
        }
        if (attempt === 2) {
          return Promise.reject(new TypeError("network down"));
        }
        return Promise.resolve(
          new Response(new Uint8Array([0x50, 0x4b, 0x03, 0x04]), {
            status: 200,
            headers: {
              "Content-Type": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
            },
          }),
        );
      }
      throw new Error(`unexpected asset request: ${input}`);
    });

    render(<FileLesson lesson={7} id={99} kind="docx" name="讲义.docx" />);

    const previewBtn = screen.getByRole("button", { name: "预览课件" });
    fireEvent.click(previewBtn);
    expect((await screen.findByRole("alert")).textContent).toContain("当前账号无法读取该课件");
    expect((screen.getByRole("button", { name: "预览课件" }) as HTMLButtonElement).disabled).toBe(false);

    // Second attempt hits transport failure; UI stays recoverable.
    fireEvent.click(screen.getByRole("button", { name: "预览课件" }));
    expect((await screen.findByRole("alert")).textContent).toContain("暂时无法连接教学服务");
    expect((screen.getByRole("button", { name: "预览课件" }) as HTMLButtonElement).disabled).toBe(false);

    // Third attempt succeeds: error alert clears and sandboxed iframe mounts without allow-same-origin.
    fireEvent.click(screen.getByRole("button", { name: "预览课件" }));
    const iframe = await screen.findByTitle("Word 课件预览");
    expect(iframe.getAttribute("sandbox")).toBe("allow-scripts");
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.getByRole("button", { name: "关闭预览" })).toBeTruthy();
  });

  it("validates mismatched admin password locally and signs out cleanly after password rotation", async () => {
    let passwordChanged = false;
    fetchMock.mockImplementation((input: string, init?: RequestInit) => {
      if (input === "/api/v1/me") {
        return Promise.resolve(jsonResponse({ id: 1, username: "eduoj_admin", display_name: "平台管理员", global_role: "admin" }));
      }
      if (input === "/api/v1/courses") {
        return Promise.resolve(jsonResponse([]));
      }
      if (input.startsWith("/api/v1/admin/users?")) {
        return Promise.resolve(jsonResponse({page:1,page_size:20,total:1,items:[{ id: 1, username: "eduoj_admin", display_name: "平台管理员", is_active: true, global_role: "admin" }]}));
      }
      if (input === "/api/v1/admin/password" && init?.method === "POST") {
        passwordChanged = true;
        return Promise.resolve(jsonResponse(null));
      }
      throw new Error(`unexpected admin request: ${init?.method ?? "GET"} ${input}`);
    });

    render(<Classroom />);
    fireEvent.click(await screen.findByRole("button", { name: "账号菜单" }));
    fireEvent.click(await screen.findByRole("button", { name: "管理员后台" }));
    expect(await screen.findByRole("heading", { name: "管理员后台" })).toBeTruthy();
    fireEvent.click(screen.getByRole("tab", { name: "修改密码" }));

    fireEvent.change(screen.getByLabelText("当前密码"), { target: { value: "old-admin-pass-123" } });
    fireEvent.change(screen.getByLabelText("新密码"), { target: { value: "new-admin-pass-456" } });
    fireEvent.change(screen.getByLabelText("确认新密码"), { target: { value: "mismatch-pass-789" } });
    fireEvent.click(screen.getByRole("button", { name: "保存新密码" }));

    expect((await screen.findByRole("alert")).textContent).toContain("两次输入的新密码不一致");
    expect(passwordChanged).toBe(false);

    fireEvent.change(screen.getByLabelText("确认新密码"), { target: { value: "new-admin-pass-456" } });
    fireEvent.click(screen.getByRole("button", { name: "保存新密码" }));

    await waitFor(() => expect(passwordChanged).toBe(true));
    expect(await screen.findByRole("heading", { name: "登录 EduOJ" })).toBeTruthy();
    expect(screen.getByRole("status").textContent).toContain("密码已更新");
  });
});
