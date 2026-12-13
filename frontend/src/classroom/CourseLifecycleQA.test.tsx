import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { Classroom } from "./Classroom";
import { ManageCourse } from "./Management";
import { forgetSession, type Detail } from "./api";

const json = (data: unknown, status = 200, message = "ok") =>
  new Response(JSON.stringify({ code: status < 400 ? 0 : 1, data, message }), {
    status,
    headers: { "Content-Type": "application/json" },
  });

afterEach(() => {
  cleanup();
  forgetSession();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

it("lets TA view roster and add students without role overwrite, and warns when disabling invite code", async () => {
  const roster = [{ id: 1, username: "prof", display_name: "王老师", role: "teacher" }];
  const fetcher = vi.fn(async (path: string, init?: RequestInit) => {
    if (path.endsWith("/members") && (!init?.method || init.method === "GET")) {
      return json([...roster]);
    }
    if (path.endsWith("/students") && init?.method === "POST") {
      const body = JSON.parse(String(init.body));
      expect(Object.keys(body)).toEqual(["login"]);
      if (body.login === "prof") {
        return json({ added: false }, 200);
      }
      roster.push({ id: 2, username: "stu_new", display_name: "新生", role: "student" });
      return json({ added: true }, 201);
    }
    throw new Error(`unexpected ${init?.method ?? "GET"} ${path}`);
  });
  vi.stubGlobal("fetch", fetcher);

  const course: Detail = {
    id: 12,
    title: "算法基础",
    status: "draft",
    role: "ta",
    visibility: "public",
    enrollment_mode: "invite",
    join_code: "CODE8888",
    learning_open: false,
    revision: 3,
    lessons: [],
    exercises: [],
  };

  render(<ManageCourse course={course} manageMembers={false} refresh={vi.fn()} back={vi.fn()} />);

  expect(await screen.findByText("王老师")).toBeTruthy();
  expect(screen.queryByLabelText("课程角色")).toBeNull();
  expect(screen.queryByRole("button", { name: "移除" })).toBeNull();
  expect(screen.queryByRole("button", { name: "归档课程" })).toBeNull();
  expect(screen.queryByRole("button", { name: "删除课程" })).toBeNull();
  fireEvent.click(screen.getByText("课程设置"));
  expect(screen.getByText("CODE8888")).toBeTruthy();

  // Adding a new student updates roster and shows success notice.
  fireEvent.change(screen.getByLabelText("用户名或邮箱"), { target: { value: "stu_new" } });
  fireEvent.click(screen.getByRole("button", { name: "添加学生" }));
  expect(await screen.findByText("学生已添加。")).toBeTruthy();
  expect(await screen.findByText("新生")).toBeTruthy();

  // Re-adding existing teacher reports unchanged role.
  fireEvent.change(screen.getByLabelText("用户名或邮箱"), { target: { value: "prof" } });
  fireEvent.click(screen.getByRole("button", { name: "添加学生" }));
  expect(await screen.findByText("该用户已在本课，角色未改变。")).toBeTruthy();

  // Switching join mode off invite displays warning that current invite code will be revoked.
  fireEvent.change(screen.getByLabelText("加入方式"), { target: { value: "manual" } });
  expect(screen.getByText("保存后当前邀请码失效。")).toBeTruthy();
});

it("confirms before closing learning access and shows closed/archived banners to enrolled students", async () => {
  const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValueOnce(true);
  let closed = false;
  const teacherCourse: Detail = {
    id: 15,
    title: "计算机网络",
    status: "published",
    role: "teacher",
    visibility: "private",
    enrollment_mode: "manual",
    learning_open: true,
    revision: 6,
    lessons: [],
    exercises: [],
  };

  const fetcher = vi.fn(async (path: string, init?: RequestInit) => {
    if (path.endsWith("/me")) return json({ id: 1, username: "prof", display_name: "教师", global_role: "user" });
    if (path.endsWith("/courses")) return json([teacherCourse]);
    if (path.endsWith("/courses/15")) return json({ ...teacherCourse, learning_open: !closed, revision: closed ? 7 : 6 });
    if (path.endsWith("/learning-access") && init?.method === "PATCH") {
      expect(JSON.parse(String(init.body))).toEqual({ learning_open: false, revision: 6 });
      closed = true;
      return json({ revision: 7 });
    }
    throw new Error(`unexpected ${path}`);
  });
  vi.stubGlobal("fetch", fetcher);

  render(<Classroom />);
  fireEvent.click(await screen.findByRole("button", { name: /计算机网络/ }));
  const closeBtn = await screen.findByRole("button", { name: "关闭学习入口" });

  // Cancel confirmation -> no PATCH sent.
  fireEvent.click(closeBtn);
  expect(fetcher.mock.calls.some(([p]) => String(p).endsWith("/learning-access"))).toBe(false);

  // Confirm -> PATCH sent and button flips to 开始授课.
  fireEvent.click(closeBtn);
  expect(await screen.findByRole("button", { name: "开始授课" })).toBeTruthy();
  expect(confirm).toHaveBeenCalledTimes(2);

  // Student view on unopened course sees waiting banner and still keeps Grades tab.
  cleanup();
  forgetSession();
  const studentCourse: Detail = {
    id: 16,
    title: "编译原理",
    status: "draft",
    role: "student",
    visibility: "private",
    enrollment_mode: "manual",
    learning_open: false,
    revision: 2,
    lessons: [],
    exercises: [],
  };
  vi.stubGlobal(
    "fetch",
    vi.fn(async (path: string) => {
      if (path.endsWith("/me")) return json({ id: 9, username: "stu", display_name: "学生", global_role: "user" });
      if (path.endsWith("/courses")) return json([studentCourse]);
      if (path.endsWith("/courses/16")) return json(studentCourse);
      throw new Error(`unexpected ${path}`);
    }),
  );

  render(<Classroom />);
  fireEvent.click(await screen.findByRole("button", { name: /编译原理/ }));
  expect(await screen.findByText("学习入口暂未开放，已有成绩仍可查询。")).toBeTruthy();
  expect(screen.getByRole("button", { name: "成绩簿" })).toBeTruthy();
  expect(screen.queryByRole("button", { name: "开始授课" })).toBeNull();
  expect(screen.queryByRole("button", { name: "选课与成员" })).toBeNull();
  await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
});

it("reloads the roster after removal and clears invite rotation on a new revision", async()=>{
 let removed=false;
 const refresh=vi.fn();
 vi.spyOn(window,"confirm").mockReturnValue(true);
 vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit)=>{
  if(init.method==="DELETE"){removed=true;return json(null)}
  return json(removed?[]:[{id:12,display_name:"被移除学生",username:"stu",role:"student"}])
 }));
 const course:Detail={id:4,title:"课程甲",revision:1,role:"teacher",status:"published",visibility:"public",enrollment_mode:"invite",join_code:"OLD12345",lessons:[],exercises:[]};
 const props={course,manageMembers:true,refresh,back:vi.fn()};
 const ui=render(<ManageCourse {...props}/>);
 fireEvent.click(await screen.findByText("移除"));
 await waitFor(()=>expect(screen.queryByText("被移除学生")).toBeNull());
 expect(refresh).toHaveBeenCalled();
 fireEvent.click(screen.getByText("课程设置"));
 fireEvent.click(screen.getByLabelText(/更换邀请码/));
 ui.rerender(<ManageCourse {...props} course={{...course,revision:2,title:"课程乙",join_code:"NEW12345"}}/>);
 expect((screen.getByLabelText(/更换邀请码/) as HTMLInputElement).checked).toBe(false);
 expect((screen.getByLabelText("课程名称") as HTMLInputElement).value).toBe("课程乙");
 ui.rerender(<ManageCourse {...props} course={{...course,revision:3,archived_at:"2026-12-12"}}/>);
 expect(screen.queryByText("保存设置")).toBeNull();
 expect(screen.getByText("解除归档")).toBeTruthy();
});
