import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Classroom } from "./Classroom";
import { forgetSession, type Detail } from "./api";
import "./test-editor-layout";

const json = (data: unknown, status = 200, message = "ok") =>
  new Response(JSON.stringify({ code: status < 400 ? 0 : 1, data, message }), {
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
});

afterEach(() => {
  cleanup();
  forgetSession();
  sessionStorage.clear();
  localStorage.clear();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("Lesson draft/saved preview and permission-aware paging QA (082e412)", () => {
  it("blocks preview on save failure and opens the created lesson at 1/1 after save-and-preview succeeds", async () => {
    const course: Detail = {
      id: 31,
      title: "空课程演示",
      status: "draft",
      role: "teacher",
      learning_open: false,
      revision: 1,
      chapters: [],
      lessons: [],
      choices: [],
      exercises: [],
    };
    let postAttempt = 0;
    const fetcher = vi.fn(async (url: string, init?: RequestInit) => {
      if (url.endsWith("/me")) return json({ id: 10, display_name: "王老师", global_role: "user" });
      if (url.endsWith("/courses")) return json([course]);
      if (url.endsWith("/courses/31")) return json(course);
      if (url.endsWith("/courses/31/lessons") && init?.method === "POST") {
        postAttempt++;
        if (postAttempt === 1) return json(null, 409, "课程内容已变更，请刷新后重试");
        const body = JSON.parse(String(init.body));
        course.revision = 2;
        course.lessons = [
          {
            id: 41,
            title: body.title,
            content_md: "服务端落盘正文",
            content_type: "markdown",
            is_visible: body.is_visible,
            asset_visible: body.asset_visible,
            revision: 1,
            sort_order: body.sort_order,
          },
        ];
        return json({ id: 41, revision: 1, course_revision: 2 }, 201);
      }
      throw new Error("unexpected fetch: " + url);
    });
    vi.stubGlobal("fetch", fetcher);

    render(<Classroom />);
    fireEvent.click(await screen.findByText("空课程演示"));
    fireEvent.click(await screen.findByRole("button", { name: "直接新增课时" }));
    fireEvent.change(screen.getByLabelText("课时标题"), { target: { value: "第一课" } });
    fireEvent.change(screen.getByLabelText("Markdown 正文"), { target: { value: "草稿正文" } });

    // Failed save-and-preview must NOT open the preview dialog and must keep the draft intact.
    fireEvent.click(screen.getByRole("button", { name: "保存并预览" }));
    expect(await screen.findByRole("alert")).toBeTruthy();
    expect(screen.queryByRole("dialog", { name: "教师课时预览" })).toBeNull();
    expect((screen.getByLabelText("课时标题") as HTMLInputElement).value).toBe("第一课");

    // Retrying save-and-preview succeeds and opens the newly saved lesson at 1 / 1.
    fireEvent.click(screen.getByRole("button", { name: "保存并预览" }));
    const dialog = await screen.findByRole("dialog", { name: "教师课时预览" });
    const preview = within(dialog);
    expect(await preview.findByText("服务端落盘正文")).toBeTruthy();
    expect(preview.getByText("1 / 1")).toBeTruthy();
    expect(preview.getByRole("button", { name: "上一课时" }).matches(":disabled")).toBe(true);
    expect(preview.getByRole("button", { name: "下一课时" }).matches(":disabled")).toBe(true);

    fireEvent.click(preview.getByRole("button", { name: "返回课程" }));
    expect(screen.queryByRole("dialog", { name: "教师课时预览" })).toBeNull();
    expect(screen.getByRole("button", { name: "第一课" })).toBeTruthy();
  });

  it("previews a newly selected local docx without uploading, rejects bad files, and preserves the file for saving", async () => {
    const course: Detail = {
      id: 32,
      title: "课件预览课",
      status: "draft",
      role: "teacher",
      learning_open: false,
      revision: 1,
      chapters: [],
      lessons: [],
      choices: [],
      exercises: [],
    };
    const uploads: string[] = [];
    let assetReads = 0;
    const fetcher = vi.fn(async (url: string, init?: RequestInit) => {
      if (url.endsWith("/me")) return json({ id: 10, display_name: "王老师", global_role: "user" });
      if (url.endsWith("/courses")) return json([course]);
      if (url.endsWith("/courses/32")) return json(course);
      if (url.includes("/courses/32/assets") && init?.method === "POST") {
        uploads.push(url);
        return json({ id: 88, content_type: "docx" });
      }
      if (url.includes("/asset")) {
        assetReads++;
        return new Response(new Uint8Array([1, 2, 3]));
      }
      if (url.endsWith("/courses/32/lessons") && init?.method === "POST") {
        const body = JSON.parse(String(init.body));
        expect(body.asset_id).toBe(88);
        course.lessons = [
          {
            id: 52,
            title: body.title,
            content_md: null,
            content_type: "docx",
            asset_id: 88,
            filename: "lecture.docx",
            is_visible: false,
            asset_visible: false,
            revision: 1,
            sort_order: 0,
          },
        ];
        return json({ id: 52, revision: 1, course_revision: 2 }, 201);
      }
      throw new Error("unexpected fetch: " + url);
    });
    vi.stubGlobal("fetch", fetcher);

    render(<Classroom />);
    fireEvent.click(await screen.findByText("课件预览课"));
    fireEvent.click(await screen.findByRole("button", { name: "直接新增课时" }));
    fireEvent.change(screen.getByLabelText("课时标题"), { target: { value: "文档课" } });
    fireEvent.change(screen.getByLabelText("课时格式"), { target: { value: "docx" } });

    const fileInput = screen.getByLabelText(/课件文件/) as HTMLInputElement;
    // Wrong extension blocked before opening preview.
    const badFile = new File(["oops"], "notes.txt", { type: "text/plain" });
    fireEvent.change(fileInput, { target: { files: [badFile] } });
    fireEvent.click(screen.getByRole("button", { name: "预览课时" }));
    expect(await screen.findByRole("alert")).toBeTruthy();
    expect(screen.queryByRole("dialog", { name: "教师课时预览" })).toBeNull();

    // Valid local docx previews via arrayBuffer() without uploading or calling asset endpoint.
    const validFile = new File(["fake-docx"], "lecture.docx", {
      type: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
    });
    validFile.arrayBuffer = async () => new Uint8Array([80, 75, 3, 4]).buffer;
    fireEvent.change(fileInput, { target: { files: [validFile] } });
    fireEvent.click(screen.getByRole("button", { name: "预览课时" }));

    const dialog = await screen.findByRole("dialog", { name: "教师课时预览" });
    const preview = within(dialog);
    expect(await preview.findByTitle("Word 课件预览")).toBeTruthy();
    expect(preview.getByRole("button", { name: "关闭预览" })).toBeTruthy();
    expect(preview.queryByRole("button", { name: "下载原文件" })).toBeNull();
    expect(uploads).toHaveLength(0);
    expect(assetReads).toBe(0);

    // Returning to edit keeps the selected local file so saving uploads it cleanly.
    fireEvent.click(preview.getByRole("button", { name: "返回编辑" }));
    expect(screen.queryByRole("dialog", { name: "教师课时预览" })).toBeNull();
    expect(screen.queryByText(/请选择 30 MiB 以内/)).toBeNull();
    fireEvent.submit(fileInput.form!);
    await waitFor(() => expect(uploads).toHaveLength(1));
    expect(uploads[0]).toContain("lecture.docx");
  });

  it("pages a cross-chapter draft in its tentative chapter order and enforces student read-only paging boundaries", async () => {
    const teacherCourse: Detail = {
      id: 33,
      title: "跨章翻页课",
      status: "published",
      role: "teacher",
      learning_open: true,
      revision: 3,
      chapters: [
        { id: 1, title: "第一章", sort_order: 10, is_visible: true, is_free_preview: false },
        { id: 2, title: "第二章（隐藏）", sort_order: 20, is_visible: false, is_free_preview: false },
      ],
      lessons: [
        { id: 1, title: "第一章课", content_md: "内容一", chapter_id: 1, sort_order: 10, is_visible: true, asset_visible: true, revision: 1 },
        { id: 2, title: "隐藏章课", content_md: "隐藏内容", chapter_id: 2, sort_order: 10, is_visible: true, asset_visible: true, revision: 1 },
      ],
      choices: [],
      exercises: [],
    };
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        if (url.endsWith("/me")) return json({ id: 10, display_name: "林老师", global_role: "user" });
        if (url.endsWith("/courses")) return json([teacherCourse]);
        if (url.endsWith("/courses/33")) return json(teacherCourse);
        throw new Error("unexpected fetch: " + url);
      }),
    );

    render(<Classroom />);
    fireEvent.click(await screen.findByText("跨章翻页课"));
    fireEvent.click(await screen.findByRole("button", { name: "编辑课时 第一章课" }));
    fireEvent.change(screen.getByLabelText("所属章节"), { target: { value: "2" } });
    fireEvent.change(screen.getByLabelText("课时排序号"), { target: { value: "50" } });
    fireEvent.change(screen.getByLabelText("课时标题"), { target: { value: "移至第二章草稿" } });
    fireEvent.click(screen.getByRole("button", { name: "预览课时" }));

    const dialog = await screen.findByRole("dialog", { name: "教师课时预览" });
    const preview = within(dialog);
    // Draft moved to Chapter 2 with sort_order 50 now sits at 2 / 2 after 隐藏章课.
    expect(preview.getByText("2 / 2")).toBeTruthy();
    expect(preview.getByRole("button", { name: "下一课时" }).matches(":disabled")).toBe(true);
    fireEvent.click(preview.getByRole("button", { name: "上一课时" }));
    expect(preview.getByText("1 / 2")).toBeTruthy();
    expect(preview.getByText("隐藏内容")).toBeTruthy();

    // Cancel event (Esc) closes preview and retains the edited draft.
    fireEvent(dialog, new Event("cancel", { cancelable: true }));
    expect(screen.queryByRole("dialog", { name: "教师课时预览" })).toBeNull();
    expect((screen.getByLabelText("课时标题") as HTMLInputElement).value).toBe("移至第二章草稿");

    cleanup();
    forgetSession();
    sessionStorage.clear();

    // Enrolled student only sees server-authorized visible lessons and no teacher preview controls.
    const studentCourse: Detail = {
      ...teacherCourse,
      role: "student",
      chapters: [teacherCourse.chapters![0]],
      lessons: [
        teacherCourse.lessons[0],
        { id: 3, title: "第一章第二节", content_md: "内容三", chapter_id: 1, sort_order: 20, is_visible: true, asset_visible: true, revision: 1 },
      ],
    };
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        if (url.endsWith("/me")) return json({ id: 22, display_name: "学生甲", global_role: "user" });
        if (url.endsWith("/courses")) return json([studentCourse]);
        if (url.endsWith("/courses/33")) return json(studentCourse);
        throw new Error("unexpected fetch: " + url);
      }),
    );

    render(<Classroom />);
    fireEvent.click(await screen.findByText("跨章翻页课"));
    expect(await screen.findByText("内容一")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "预览已保存课时" })).toBeNull();
    expect(screen.queryByRole("button", { name: "编辑课时 第一章课" })).toBeNull();
    expect(screen.getByText("1 / 2")).toBeTruthy();
    expect(screen.getByRole("button", { name: "上一课时" }).matches(":disabled")).toBe(true);
    expect(screen.getByRole("button", { name: "下一课时" }).matches(":disabled")).toBe(false);

    fireEvent.click(screen.getByRole("button", { name: "下一课时" }));
    expect(await screen.findByText("内容三")).toBeTruthy();
    expect(screen.getByText("2 / 2")).toBeTruthy();
    expect(screen.getByRole("button", { name: "下一课时" }).matches(":disabled")).toBe(true);
  });
});
