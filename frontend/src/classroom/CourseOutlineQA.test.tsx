import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Classroom } from "./Classroom";
import { forgetSession, type Account, type Detail } from "./api";
import "./test-editor-layout";

const json = (data: unknown, status = 200) =>
  new Response(JSON.stringify({ code: 0, message: "ok", data }), {
    status,
    headers: { "Content-Type": "application/json" },
  });

const fail = (status: number, message: string) =>
  new Response(JSON.stringify({ code: 1, message, data: null }), {
    status,
    headers: { "Content-Type": "application/json" },
  });

function stubMobileMatchMedia(matches: boolean) {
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

const originalShow = Object.getOwnPropertyDescriptor(HTMLDialogElement.prototype, "showModal");
const originalClose = Object.getOwnPropertyDescriptor(HTMLDialogElement.prototype, "close");

afterEach(() => {
  if (originalShow) Object.defineProperty(HTMLDialogElement.prototype, "showModal", originalShow);
  else Reflect.deleteProperty(HTMLDialogElement.prototype, "showModal");
  if (originalClose) Object.defineProperty(HTMLDialogElement.prototype, "close", originalClose);
  else Reflect.deleteProperty(HTMLDialogElement.prototype, "close");
  cleanup();
  forgetSession();
  sessionStorage.clear();
  localStorage.clear();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("CourseOutline and single-lesson workspace QA (Batch 2)", () => {
  it("opens and closes the mobile dialog drawer via button, backdrop, and lesson selection with focus transfer", async () => {
    stubMobileMatchMedia(true);
    const showModal = vi.fn(function (this: HTMLDialogElement) {
      this.setAttribute("open", "");
    });
    const closeDialog = vi.fn(function (this: HTMLDialogElement) {
      this.removeAttribute("open");
    });
    HTMLDialogElement.prototype.showModal = showModal;
    HTMLDialogElement.prototype.close = closeDialog;

    const detail: Detail = {
      id: 21,
      title: "超长课程标题测试_MobileCourseDrawerAndFocusTransferVerification",
      status: "published",
      role: "student",
      learning_open: true,
      visibility: "public",
      chapters: [{ id: 1, title: "第一章_超长章节名称测试_LongChapterHeadingWithoutSpaces", sort_order: 1, is_visible: true, is_free_preview: false }],
      lessons: [
        { id: 101, chapter_id: 1, title: "第一课_超长课时标题测试", content_md: "首节正文", is_visible: true, revision: 1, sort_order: 1 },
        { id: 102, chapter_id: 1, title: "第二课_目标课时", content_md: "次节正文", is_visible: true, revision: 1, sort_order: 2 },
      ],
      choices: [],
      exercises: [],
    };

    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        if (url.endsWith("/me")) return json({ id: 7, username: "stu", display_name: "移动同学", global_role: "user" });
        if (url.endsWith("/courses")) return json([detail]);
        if (url.endsWith("/courses/21")) return json(detail);
        throw new Error(url);
      })
    );

    render(<Classroom />);
    fireEvent.click(await screen.findByText(detail.title));
    expect(await screen.findByText("首节正文")).toBeTruthy();

    // Open mobile dialog drawer and dismiss via backdrop click.
    const drawerBtn = screen.getByRole("button", { name: "目录" });
    fireEvent.click(drawerBtn);
    expect(showModal).toHaveBeenCalledTimes(1);
    const dialog = document.querySelector("dialog.outline-drawer") as HTMLDialogElement;
    expect(dialog.hasAttribute("open")).toBe(true);
    fireEvent.click(dialog);
    expect(closeDialog).toHaveBeenCalledTimes(1);
    expect(dialog.hasAttribute("open")).toBe(false);

    // Re-open drawer, select lesson 2 -> drawer closes and focus moves to the new lesson heading.
    fireEvent.click(drawerBtn);
    expect(showModal).toHaveBeenCalledTimes(2);
    fireEvent.click(screen.getByRole("button", { name: "第二课_目标课时" }));
    expect(closeDialog).toHaveBeenCalledTimes(2);
    expect(await screen.findByText("次节正文")).toBeTruthy();
    expect(document.activeElement?.classList.contains("lesson-heading")).toBe(true);
    expect(document.activeElement?.textContent).toBe("第二课_目标课时");
  });

  it("handles empty lessons gracefully while keeping course actions reachable, and binds file download to the active lesson", async () => {
    const emptyCourse: Detail = {
      id: 30,
      title: "空课时课程",
      status: "published",
      role: "student",
      learning_open: true,
      visibility: "public",
      chapters: [],
      lessons: [],
      choices: [],
      exercises: [],
    };
    const fileCourse: Detail = {
      id: 31,
      title: "文件课件课程",
      status: "published",
      role: "student",
      learning_open: true,
      visibility: "public",
      chapters: [],
      lessons: [
        { id: 201, title: "文档课时", content_md: null, content_type: "docx", asset_id: 501, filename: "guide.docx", is_visible: true, asset_visible: true, revision: 1, sort_order: 1 },
        { id: 202, title: "幻灯课时", content_md: null, content_type: "slide_pdf", asset_id: 502, filename: "slides.pdf", is_visible: true, asset_visible: true, revision: 1, sort_order: 2 },
      ],
      choices: [],
      exercises: [],
    };

    const downloads: string[] = [];
    const createUrl = vi.fn(() => "blob:eduoj-test");
    const revokeUrl = vi.fn();
    vi.stubGlobal("URL", class extends URL { static createObjectURL = createUrl; static revokeObjectURL = revokeUrl; });
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});

    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        if (url.endsWith("/me")) return json({ id: 8, username: "stu2", display_name: "学生二", global_role: "user" });
        if (url.endsWith("/courses")) return json([emptyCourse, fileCourse]);
        if (url.endsWith("/courses/30")) return json(emptyCourse);
        if (url.endsWith("/courses/31")) return json(fileCourse);
        if (url.includes("/asset?asset_id=")) {
          downloads.push(url);
          return new Response(new Uint8Array([1, 2, 3]), { status: 200 });
        }
        throw new Error(url);
      })
    );

    render(<Classroom />);
    fireEvent.click(await screen.findByText("空课时课程"));
    expect(await screen.findByText("暂无可查看的课时。")).toBeTruthy();
    expect(screen.getByRole("button", { name: "课程内容" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "我的提交" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "成绩簿" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "下一课时" })).toBeNull();

    // Return home via header back button and open file course.
    fireEvent.click(screen.getByRole("button", { name: "← 全部课程" }));
    fireEvent.click(await screen.findByText("文件课件课程"));
    expect(await screen.findByText("guide.docx")).toBeTruthy();

    // Switch to lesson 2 and download slides.pdf -> bound to lesson 202 and asset 502.
    fireEvent.click(screen.getByRole("button", { name: "幻灯课时" }));
    expect(await screen.findByText("slides.pdf")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "下载原文件" }));
    await waitFor(() => expect(downloads).toEqual(["/api/v1/lessons/202/asset?asset_id=502"]));
    expect(clickSpy).toHaveBeenCalledTimes(1);
  });

  it("falls back from a hidden lesson during student preview and restores the hidden lesson on return, with trial labels", async () => {
    const staffDetail: Detail = {
      id: 40,
      title: "隐藏课时预览测试",
      status: "published",
      role: "teacher",
      learning_open: true,
      visibility: "public",
      enrollment_mode: "self",
      revision: 3,
      chapters: [],
      lessons: [
        { id: 301, title: "公开课时", content_md: "学生可见内容", is_visible: true, asset_visible: true, revision: 1, sort_order: 1 },
        { id: 302, title: "隐藏备课课时", content_md: "仅教职可见备课稿", is_visible: false, asset_visible: true, revision: 1, sort_order: 2 },
      ],
      choices: [
        { id: 11, lesson_id: 301, title: "多选演练", prompt_md: "选两项", type: "multiple_choice", options: ["甲", "乙", "丙"], partial_credit: true, max_score: 10, revision: 1, is_visible: true },
      ],
      exercises: [
        { id: 12, lesson_id: 302, title: "隐藏编程题", prompt_md: "内部题面", languages: ["python3", "c"], samples: [], time_limit_ms: 1000, memory_limit_mb: 64, is_visible: false, revision: 1 },
      ],
    };
    const studentProjection: Detail = {
      ...staffDetail,
      role: "student",
      lessons: [staffDetail.lessons[0]],
      exercises: [],
    };

    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        if (url.endsWith("/me")) return json({ id: 2, username: "t1", display_name: "王老师", global_role: "user" });
        if (url.endsWith("/courses")) return json([staffDetail]);
        if (url.endsWith("/courses/40")) return json(staffDetail);
        if (url.endsWith("/courses/40?view=student")) return json(studentProjection);
        throw new Error(url);
      })
    );

    render(<Classroom />);
    fireEvent.click(await screen.findByText("隐藏课时预览测试"));

    fireEvent.click(await screen.findByRole("button",{name:"公开课时"}));
    // Select checkboxes in lesson 1 (trial label is "试答"), then navigate to hidden lesson 2 (trial label is "试答判题").
    expect(await screen.findByRole("button", { name: "试答" })).toBeTruthy();
    fireEvent.click(screen.getByRole("checkbox", { name: "A · 甲" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "C · 丙" }));

    fireEvent.click(screen.getByRole("button", { name: "隐藏备课课时" }));
    expect(await screen.findByText("仅教职可见备课稿")).toBeTruthy();
    expect(await screen.findByRole("button", { name: "试答判题" })).toBeTruthy();
    expect(sessionStorage.getItem("eduoj:lesson:2:40")).toBe("302");

    // Enter student preview while positioned on hidden lesson 302 -> falls back to visible lesson 301 without overwriting teacher position.
    fireEvent.click(screen.getByRole("button", { name: "查看学生视图" }));
    expect(await screen.findByText("学生视图 · 只读")).toBeTruthy();
    expect(await screen.findByText("学生可见内容")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "隐藏备课课时" })).toBeNull();
    expect(screen.queryByRole("button", { name: "试答" })).toBeNull();
    expect(screen.queryByRole("button", { name: "提交答案" })).toBeNull();
    expect((screen.getByRole("checkbox", { name: "A · 甲" }) as HTMLInputElement).checked).toBe(false);
    expect(sessionStorage.getItem("eduoj:lesson:2:40")).toBe("302");

    // Return to teaching workbench -> lands back on hidden lesson 302; switching back to lesson 301 keeps multi-choice draft intact.
    fireEvent.click(screen.getByRole("button", { name: "返回教学工作台" }));
    expect(await screen.findByText("仅教职可见备课稿")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "公开课时" }));
    expect((await screen.findByRole("checkbox", { name: "A · 甲" }) as HTMLInputElement).checked).toBe(true);
    expect((screen.getByRole("checkbox", { name: "C · 丙" }) as HTMLInputElement).checked).toBe(true);
  });

  it("isolates saved lesson positions per user, does not present student enrollment in admin workbench, and keeps guest mode on header logo click", async () => {
    // Pre-seed another user's position for course 50 to prove user-scoped isolation.
    sessionStorage.setItem("eduoj:lesson:99:50", "502");

    let adminAccount: Account | null = null;
    let adminRole = "guest";
    let joinedCalls = 0;

    const makeDetail = (): Detail => ({
      id: 50,
      title: "公开自助测试课",
      status: "published",
      role: adminAccount ? adminRole : "guest",
      learning_open: true,
      visibility: "public",
      enrollment_mode: "self",
      lessons: [
        { id: 501, title: "导学课", content_md: "公开导学内容", is_visible: true, asset_visible: true, is_free_preview: true, revision: 1, sort_order: 1 },
        { id: 502, title: "进阶课", content_md: "进阶内容", is_visible: true, asset_visible: true, is_free_preview: true, revision: 1, sort_order: 2 },
      ],
      choices: [],
      exercises: [],
    });

    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        if (url.endsWith("/me")) return adminAccount ? json(adminAccount) : fail(401, "未登录");
        if (url.endsWith("/auth/refresh")) return fail(401, "未登录");
        if (url.endsWith("/auth/login")) {
          adminAccount = { id: 1, username: "admin", display_name: "管理员", global_role: "admin" };
          return json({ access_token: "tok-a" });
        }
        if (url.endsWith("/courses")) return json([makeDetail()]);
        if (url.endsWith("/courses/50")) return json(makeDetail());
        if (url.endsWith("/courses/50/join") && init?.method === "POST") {
          joinedCalls += 1;
          adminRole = "student";
          return json(null);
        }
        throw new Error(url);
      })
    );

    render(<Classroom />);

    // Guest browses public course, enters lesson, then clicks header EduOJ logo -> stays in guest public catalog.
    expect(await screen.findByRole("heading", { name: "登录 EduOJ" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "浏览公开课程" }));
    fireEvent.click(await screen.findByText("公开自助测试课"));
    expect(await screen.findByText("公开导学内容")).toBeTruthy();
    fireEvent.click(screen.getByRole("link", { name: "EduOJ" }));
    expect(await screen.findByRole("heading", { name: "公开课程" })).toBeTruthy();

    // Return to login, sign in as admin -> does not inherit user 99's stored lesson 502, and can directly manage the course without enrollment.
    fireEvent.click(screen.getByRole("button", { name: "返回登录" }));
    fireEvent.change(screen.getByLabelText("用户名或邮箱"), { target: { value: "admin" } });
    fireEvent.change(screen.getByLabelText("密码"), { target: { value: "AdminPass123456" } });
    fireEvent.click(screen.getByRole("button", { name: "登录" }));
    fireEvent.click(await screen.findByText("公开自助测试课"));

    fireEvent.click(await screen.findByRole("button",{name:"导学课"}));
    expect(await screen.findByText("公开导学内容")).toBeTruthy();
    expect(sessionStorage.getItem("eduoj:lesson:1:50")).toBe("501");

    expect(screen.getByRole("button",{name:"关闭学习入口"})).toBeTruthy();
    expect(joinedCalls).toBe(0);
    await waitFor(() => expect(screen.queryByRole("button", { name: "加入课程" })).toBeNull());
  });
});
