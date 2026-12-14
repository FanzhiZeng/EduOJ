import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Catalog, SiteHeader } from "./Catalog";
import { Classroom } from "./Classroom";
import { forgetSession, type Account, type Course } from "./api";

const reply = (data: unknown, status = 200) =>
  new Response(JSON.stringify({ code: 0, message: "ok", data }), {
    status,
    headers: { "Content-Type": "application/json" },
  });

const failReply = (status: number, message: string) =>
  new Response(JSON.stringify({ code: 1, message, data: null }), {
    status,
    headers: { "Content-Type": "application/json" },
  });

const normalUser: Account = {
  id: 11,
  username: "mixed_user",
  display_name: "林同学",
  global_role: "user",
};

const adminUser: Account = {
  id: 1,
  username: "root_admin",
  display_name: "平台管理员",
  global_role: "admin",
};

afterEach(() => {
  cleanup();
  forgetSession();
  vi.unstubAllGlobals();
});

describe("Catalog and SiteHeader QA (Batch 1)", () => {
  it("scopes courses accurately across teacher/ta/student/admin/guest roles and status labels", () => {
    const courses: Course[] = [
      { id: 1, role: "teacher", title: "软件工程实践", slug: "se-practice", status: "published", learning_open: true, visibility: "private" },
      { id: 2, role: "ta", title: "数据结构助教班", slug: "ds-ta", status: "draft", learning_open: false, visibility: "private" },
      { id: 3, role: "student", title: "往期 C++ 归档课", slug: "cpp-old", status: "archived", archived_at: "2026-01-01T00:00:00Z", learning_open: true, visibility: "public" },
      { id: 4, role: "guest", title: "公开归档课", slug: "pub-arch", status: "archived", archived_at: "2026-01-01T00:00:00Z", learning_open: false, visibility: "public" },
      { id: 5, role: "guest", title: "Python 公开选修", slug: "python-open", status: "published", learning_open: true, visibility: "public" },
      { id: 6, role: "guest", title: "未入课私有课", slug: "secret-lab", status: "published", learning_open: true, visibility: "private" },
    ];

    const select = vi.fn();
    const { rerender } = render(<Catalog user={normalUser} courses={courses} select={select} retry={vi.fn()} />);

    expect(screen.getByRole("heading", { name: "我的课程" })).toBeTruthy();
    expect(screen.getByText("软件工程实践")).toBeTruthy();
    expect(screen.getByText("数据结构助教班")).toBeTruthy();
    expect(screen.getByText("往期 C++ 归档课")).toBeTruthy();
    expect(screen.getByText("尚未开课")).toBeTruthy();
    expect(screen.getByText("已归档")).toBeTruthy();
    expect(screen.queryByText("公开归档课")).toBeNull();
    expect(screen.queryByText("Python 公开选修")).toBeNull();
    expect(screen.queryByText("未入课私有课")).toBeNull();

    // Check cover artwork selection by title/slug.
    const cppImg = screen.getByRole("button", { name: /往期 C\+\+ 归档课/ }).querySelector("img");
    const seImg = screen.getByRole("button", { name: /软件工程实践/ }).querySelector("img");
    expect(cppImg?.getAttribute("src")).toBe("/terminal.svg");
    expect(seImg?.getAttribute("src")).toBe("/book.svg");

    // In join mode, only unjoined non-archived public courses appear.
    fireEvent.click(screen.getByRole("button", { name: "加入课程" }));
    expect(screen.getByRole("heading", { name: "加入课程" })).toBeTruthy();
    expect(screen.getByText("Python 公开选修")).toBeTruthy();
    expect(screen.queryByText("公开归档课")).toBeNull();
    expect(screen.queryByText("未入课私有课")).toBeNull();
    expect(screen.queryByText("软件工程实践")).toBeNull();

    // Admin sees all courses including unassigned private course.
    rerender(<Catalog user={adminUser} courses={courses} select={select} retry={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "返回课程" }));
    expect(screen.getByRole("button", { name: "加入课程" })).toBeTruthy();
    expect(screen.getByRole("heading", { name: "全部课程" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /未入课私有课/ }));
    expect(select).toHaveBeenCalledWith(6);

    // Anonymous guest sees only non-archived public courses and no join controls.
    rerender(<Catalog courses={courses} select={select} retry={vi.fn()} />);
    expect(screen.getByRole("heading", { name: "公开课程" })).toBeTruthy();
    expect(screen.getByText("Python 公开选修")).toBeTruthy();
    expect(screen.queryByText("公开归档课")).toBeNull();
    expect(screen.queryByText("未入课私有课")).toBeNull();
    expect(screen.queryByRole("button", { name: "加入课程" })).toBeNull();
    expect(screen.queryByText("使用邀请码加入课程")).toBeNull();
  });

  it("enables home search strictly above 6 courses, resets query on view switch, and handles long course names", () => {
    const six: Course[] = Array.from({ length: 6 }, (_, i) => ({
      id: i + 1,
      role: "student",
      title: `课程 ${i + 1}`,
      status: "published",
      learning_open: true,
      visibility: "public",
    }));

    const select = vi.fn();
    const { rerender } = render(<Catalog user={normalUser} courses={six} select={select} retry={vi.fn()} />);
    expect(screen.queryByRole("searchbox", { name: "搜索课程" })).toBeNull();

    const longTitle = "超长课程名称测试_SuperLongUnbrokenCourseTitleWithoutSpaces_2026AutumnEdition";
    const seven: Course[] = [
      ...six,
      { id: 7, role: "student", title: longTitle, slug: "python-long", status: "published", learning_open: true, visibility: "private" },
    ];
    rerender(<Catalog user={normalUser} courses={seven} select={select} retry={vi.fn()} />);

    const search = screen.getByRole("searchbox", { name: "搜索课程" }) as HTMLInputElement;
    fireEvent.change(search, { target: { value: "  unbroken  " } });
    expect(screen.getByText(longTitle)).toBeTruthy();
    expect(screen.queryByText("课程 1")).toBeNull();

    fireEvent.change(search, { target: { value: "无匹配关键词" } });
    expect(screen.getByText("没有匹配的课程。")).toBeTruthy();
    expect(screen.queryByText("还没有加入课程。")).toBeNull();

    // Switching to join view and back resets the search query.
    fireEvent.click(screen.getByRole("button", { name: "加入课程" }));
    expect(screen.getByText("暂无可浏览的公开课程。")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "返回课程" }));
    expect((screen.getByRole("searchbox", { name: "搜索课程" }) as HTMLInputElement).value).toBe("");
    fireEvent.click(screen.getByRole("button", { name: new RegExp(longTitle) }));
    expect(select).toHaveBeenCalledWith(7);
  });

  it("allows an unenrolled user with an empty course list to join via invite code and reports invalid codes", async () => {
    const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
      if (url.endsWith("/courses/join-by-code") && init?.method === "POST") {
        const body = JSON.parse(String(init.body));
        if (body.code === "BADCODE1") return failReply(403, "邀请码无效或已过期");
        if (body.code === "JOIN2026") return reply({ id: 42 });
      }
      throw new Error("unexpected " + url);
    });
    vi.stubGlobal("fetch", fetchMock);

    const select = vi.fn();
    render(<Catalog user={normalUser} courses={[]} select={select} retry={vi.fn()} />);

    expect(screen.getByText("还没有加入课程。")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "加入课程" }));
    expect(screen.getByText("暂无可浏览的公开课程。")).toBeTruthy();

    expect(screen.getByText("使用邀请码加入课程").closest("details")?.open).toBe(true);
    const input = screen.getByLabelText("课程邀请码");
    fireEvent.change(input, { target: { value: "BADCODE1" } });
    fireEvent.click(screen.getByRole("button", { name: "加入" }));
    expect((await screen.findByRole("alert")).textContent).toContain("邀请码无效或已过期");
    expect(select).not.toHaveBeenCalled();

    fireEvent.change(input, { target: { value: "JOIN2026" } });
    fireEvent.click(screen.getByRole("button", { name: "加入" }));
    await waitFor(() => expect(select).toHaveBeenCalledWith(42));
  });

  it("closes account menu on focusout, toggles admin panel, and prevents duplicate signOut while busy", async () => {
    const toggleAdmin = vi.fn();
    let resolveFirst!: () => void;
    let calls = 0;
    const signOut = vi.fn(
      () =>
        new Promise<void>((resolve) => {
          calls += 1;
          if (calls === 1) {
            resolveFirst = resolve;
          } else {
            resolve();
          }
        })
    );

    render(
      <div>
        <SiteHeader
          user={adminUser}
          guest={false}
          admin={false}
          boot={false}
          toggleGuest={vi.fn()}
          toggleAdmin={toggleAdmin}
          signOut={signOut}
        />
        <button>外部按钮</button>
      </div>
    );

    const trigger = screen.getByRole("button", { name: "账号菜单" });
    fireEvent.click(trigger);
    expect(trigger.getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByRole("button", { name: "管理员后台" })).toBeTruthy();

    // Moving focus outside the header menu closes it.
    const outside = screen.getByRole("button", { name: "外部按钮" });
    fireEvent.focusIn(outside);
    expect(trigger.getAttribute("aria-expanded")).toBe("false");

    // Clicking admin backend toggles admin and restores focus to trigger.
    fireEvent.click(trigger);
    fireEvent.click(screen.getByRole("button", { name: "管理员后台" }));
    expect(toggleAdmin).toHaveBeenCalledTimes(1);
    expect(trigger.getAttribute("aria-expanded")).toBe("false");
    expect(document.activeElement).toBe(trigger);

    // While signOut is in flight, button stays disabled; once settled, it re-enables.
    fireEvent.click(trigger);
    fireEvent.click(screen.getByRole("button", { name: "退出" }));
    expect(signOut).toHaveBeenCalledTimes(1);
    fireEvent.click(trigger);
    const busyLogoutBtn = screen.getByRole("button", { name: "退出" }) as HTMLButtonElement;
    expect(busyLogoutBtn.disabled).toBe(true);
    fireEvent.click(busyLogoutBtn);
    expect(signOut).toHaveBeenCalledTimes(1);

    resolveFirst();
    await waitFor(() => expect(busyLogoutBtn.disabled).toBe(false));
    fireEvent.click(busyLogoutBtn);
    await waitFor(() => expect(signOut).toHaveBeenCalledTimes(2));
  });

  it("supports guest toggle, logout error notice, and admin password rotation forced re-login", async () => {
    let signedInAs: Account | null = null;
    let failLogout = true;
    const courses: Course[] = [
      { id: 1, role: "guest", title: "公开课示例", slug: "public-demo", status: "published", learning_open: true, visibility: "public" },
      { id: 2, role: "guest", title: "仅管理员可见私有课", slug: "admin-only", status: "draft", learning_open: false, visibility: "private" },
    ];

    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        if (url.endsWith("/me")) {
          return signedInAs ? reply(signedInAs) : failReply(401, "未登录");
        }
        if (url.endsWith("/auth/refresh")) return failReply(401, "未登录");
        if (url.endsWith("/auth/login")) {
          signedInAs = adminUser;
          return reply({ access_token: "tok-admin" });
        }
        if (url.endsWith("/auth/logout")) {
          if (failLogout) {
            failLogout = false;
            return failReply(503, "暂时无法退出");
          }
          signedInAs = null;
          return reply(null);
        }
        if (url.endsWith("/courses")) {
          return reply(signedInAs?.global_role === "admin" ? courses : [courses[0]]);
        }
        if (url.includes("/admin/users?")) return reply({page:1,page_size:20,total:0,items:[]});
        if (url.endsWith("/admin/password") && init?.method === "POST") {
          signedInAs = null;
          return reply(null);
        }
        throw new Error("unexpected " + url);
      })
    );

    render(<Classroom />);

    // Starts at login screen and can toggle public catalog as guest.
    expect(await screen.findByRole("heading", { name: "登录 EduOJ" })).toBeTruthy();
    expect(document.title).toBe("登录 · EduOJ");
    fireEvent.click(screen.getByRole("button", { name: "浏览公开课程" }));
    expect(await screen.findByRole("heading", { name: "公开课程" })).toBeTruthy();
    expect(document.title).toBe("公开课程 · EduOJ");
    expect(await screen.findByText("公开课示例")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "返回登录" }));
    expect(await screen.findByRole("heading", { name: "登录 EduOJ" })).toBeTruthy();

    // Sign in as admin.
    fireEvent.change(screen.getByLabelText("用户名或邮箱"), { target: { value: "root_admin" } });
    fireEvent.change(screen.getByLabelText("密码"), { target: { value: "OldAdminPass123" } });
    fireEvent.click(screen.getByRole("button", { name: "登录" }));
    expect(await screen.findByRole("heading", { name: "全部课程" })).toBeTruthy();
    expect(await screen.findByText("仅管理员可见私有课")).toBeTruthy();

    // Failed logout displays alert banner without losing session.
    fireEvent.click(screen.getByRole("button", { name: "账号菜单" }));
    fireEvent.click(screen.getByRole("button", { name: "退出" }));
    expect((await screen.findByRole("alert")).textContent).toContain("暂时无法退出");
    expect(screen.getByRole("heading", { name: "全部课程" })).toBeTruthy();

    // Navigate to admin panel, reject mismatched password, then rotate password -> forced sign-out with notice.
    fireEvent.click(screen.getByRole("button", { name: "账号菜单" }));
    fireEvent.click(screen.getByRole("button", { name: "管理员后台" }));
    expect(await screen.findByRole("heading", { name: "管理员后台" })).toBeTruthy();
    fireEvent.click(screen.getByRole("tab", { name: "修改密码" }));

    fireEvent.change(screen.getByLabelText("当前密码"), { target: { value: "OldAdminPass123" } });
    fireEvent.change(screen.getByLabelText("新密码"), { target: { value: "NewAdminPass456" } });
    fireEvent.change(screen.getByLabelText("确认新密码"), { target: { value: "DifferentPass99" } });
    fireEvent.click(screen.getByRole("button", { name: "保存新密码" }));
    expect(await screen.findByText("两次输入的新密码不一致。")).toBeTruthy();

    fireEvent.change(screen.getByLabelText("确认新密码"), { target: { value: "NewAdminPass456" } });
    fireEvent.click(screen.getByRole("button", { name: "保存新密码" }));

    expect(await screen.findByRole("heading", { name: "登录 EduOJ" })).toBeTruthy();
    expect(screen.getByRole("status").textContent).toContain("密码已更新，请用新密码重新登录。");
  });
});
