import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {Classroom} from "./Classroom";
import {CreateCourse,ManageCourse} from "./Management";
import {forgetSession,type Detail} from "./api";

const course:Detail={
  id:8,role:"teacher",title:"编程实践",status:"draft",visibility:"private",revision:4,
  enrollment_mode:"manual",learning_open:false,lessons:[],exercises:[]
};
const json=(data:unknown,status=200)=>new Response(JSON.stringify({code:status===200?0:1,data,message:"课程已更新"}),{status});
afterEach(()=>{cleanup();forgetSession();vi.unstubAllGlobals();vi.restoreAllMocks()});

it("starts private and manual, and removes self-enrollment when switching to private",()=>{
  render(<CreateCourse/>);
  const scope=screen.getByLabelText("课程展示") as HTMLSelectElement;
  const mode=screen.getByLabelText("加入方式") as HTMLSelectElement;
  expect([scope.value,mode.value]).toEqual(["private","manual"]);
  expect(screen.queryByText("自助选课")).toBeNull();
  fireEvent.change(scope,{target:{value:"public"}});
  fireEvent.change(mode,{target:{value:"self"}});
  fireEvent.change(scope,{target:{value:"private"}});
  expect(mode.value).toBe("manual");
  expect(screen.queryByText("自助选课")).toBeNull();
});

it("sends the course revision for opening and lets a stale editor refresh",async()=>{
  let seen:unknown;
  const fetcher=vi.fn(async (path:string,init?:RequestInit)=>{
    if(path.endsWith("/me"))return json({id:1,global_role:"user",username:"teacher"});
    if(path.endsWith("/courses"))return json([course]);
    if(path.endsWith("/learning-access")){
      seen=[init?.method,JSON.parse(String(init?.body))];
      return json(null,409);
    }
    if(path.endsWith("/8"))return json(seen?{...course,learning_open:true,revision:5}:course);
    throw new Error(path);
  });
  vi.stubGlobal("fetch",fetcher);
  render(<Classroom/>);
  fireEvent.click(await screen.findByRole("button",{name:/编程实践/}));
  const confirm=vi.spyOn(window,"confirm").mockReturnValueOnce(false).mockReturnValueOnce(true);
  fireEvent.click(await screen.findByRole("button",{name:"开始授课"}));
  expect(confirm).toHaveBeenCalledWith(expect.stringContaining("0 个课时、0 份课件、0 道习题"));
  expect(seen).toBeUndefined();
  fireEvent.click(screen.getByRole("button",{name:"开始授课"}));
  expect(await screen.findByRole("alert")).toBeTruthy();
  expect(seen).toEqual(["PATCH",{learning_open:true,revision:4}]);
  fireEvent.click(screen.getByText("刷新课程"));
  expect(await screen.findByText("关闭学习入口")).toBeTruthy();
  expect(fetcher.mock.calls.some(([p])=>p.endsWith("/publish"))).toBe(false);
});

it("keeps archived rosters read-only and restores only after explicit confirmation",async()=>{
  const refresh=vi.fn();
  const confirm=vi.spyOn(window,"confirm").mockReturnValueOnce(false).mockReturnValueOnce(true);
  const fetcher=vi.fn(async (path:string,init?:RequestInit)=>{
    if(path.endsWith("/members"))return json([{id:1,role:"teacher",display_name:"教师甲",username:"prof"}]);
    if(path.endsWith("/restore")&&init?.method==="POST")return json({revision:5});
    throw new Error(path);
  });
  vi.stubGlobal("fetch",fetcher);
  const props={course:{...course,status:"archived"},refresh,back:vi.fn()};
  const ui=render(<ManageCourse {...props} manageMembers={false}/>);
  expect(await screen.findByText("教师甲")).toBeTruthy();
  expect(screen.queryByRole("button")).toBeNull();
  ui.rerender(<ManageCourse {...props} manageMembers/>);
  expect(screen.queryByText("保存设置")).toBeNull();
  expect(screen.queryByText("移除")).toBeNull();
  fireEvent.click(screen.getByText("解除归档与删除"));
  const button=screen.getByText("解除归档");
  fireEvent.click(button);
  expect(fetcher.mock.calls.some(([p])=>p.endsWith("/restore"))).toBe(false);
  fireEvent.click(button);
  await waitFor(()=>expect(refresh).toHaveBeenCalledOnce());
  expect(confirm).toHaveBeenCalledWith(expect.stringContaining("旧邀请码不会恢复"));
  expect(JSON.parse(String(fetcher.mock.calls.at(-1)?.[1]?.body))).toEqual({revision:4});
});

it("offers self enrollment before opening but never exposes a manual join action",async()=>{
  const detail={...course,visibility:"public",role:"guest",enrollment_mode:"self"};
  const fetcher=vi.fn(async (path:string)=>{
    if(path.endsWith("/me"))return json({id:1,global_role:"user",username:"stu"});
    if(path.endsWith("/courses"))return json([detail]);
    if(path.endsWith("/8"))return json(detail);
    if(path.endsWith("/join")){detail.role="student";return json(null)}
    throw new Error(path);
  });
  vi.stubGlobal("fetch",fetcher);
  render(<Classroom/>);
  fireEvent.click(await screen.findByRole("button",{name:"加入课程"}));
  fireEvent.click(await screen.findByRole("button",{name:/编程实践/}));
  fireEvent.click(await screen.findByRole("button",{name:"加入课程"}));
  expect(await screen.findByText("成绩簿")).toBeTruthy();
  expect(screen.queryByText("加入课程")).toBeNull();
  expect(screen.queryByText("开始授课")).toBeNull();
  expect(screen.queryByText("选课与成员")).toBeNull();
  cleanup();
  detail.role="guest";detail.enrollment_mode="manual";
  render(<Classroom/>);
  fireEvent.click(await screen.findByRole("button",{name:"加入课程"}));
  fireEvent.click(await screen.findByRole("button",{name:/编程实践/}));
  expect(await screen.findByText("请联系教学团队添加学生。")).toBeTruthy();
  expect(screen.queryByRole("button",{name:"加入课程"})).toBeNull();
});
