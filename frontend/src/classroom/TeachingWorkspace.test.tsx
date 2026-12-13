import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { forgetSession, type Detail } from "./api";
import { Classroom } from "./Classroom";
import { canLeaveEditor } from "./CourseOutline";
import { Grades } from "./Grades";
import { Review } from "./Review";
import { ManageCourse } from "./Management";

const json=(data:unknown)=>new Response(JSON.stringify({code:0,data}));
const course:Detail={id:3,title:"编程实践",role:"teacher",status:"published",lessons:[],revision:1,
  exercises:[{id:6,lesson_id:2,title:"求和",prompt_md:"",time_limit_ms:500,memory_limit_mb:32,samples:[]}]};
const report={
  class_view:true,average:5,max_total:10,pass_rates:{6:50},
  exercises:[{id:6,title:"求和",included:true,max_score:10},{id:7,title:"练习题",included:false,max_score:5}],
  rows:[
    {user_id:1,display_name:"甲",username:"first",total:10,scores:{6:10,7:0}},
    {user_id:2,display_name:"乙",username:"second",total:0,scores:{}}
  ]
};

afterEach(()=>{cleanup();forgetSession();vi.unstubAllGlobals();vi.restoreAllMocks()});
const button=(name:string)=>screen.getByRole("button",{name});

it("defaults to individual results on narrow screens and keeps search local across views",async()=>{
  vi.stubGlobal("matchMedia",()=>({matches:true,addEventListener:vi.fn(),removeEventListener:vi.fn()}));
  const fetcher=vi.fn(async()=>json(report));
  vi.stubGlobal("fetch",fetcher);
  render(<Grades course={3} staff/>);
  const people=await screen.findByRole("region",{name:/逐人明细/});
  expect(button("逐人明细").getAttribute("aria-pressed")).toBe("true");
  const first=within(people).getByText("first").closest("details")!;
  fireEvent.click(first.querySelector("summary")!);
  expect(within(first).getByText("0")).toBeTruthy();
  expect(within(first).queryByLabelText("暂无有效成绩")).toBeNull();
  const second=within(people).getByText("second").closest("details")!;
  fireEvent.click(second.querySelector("summary")!);
  expect(within(second).getAllByLabelText("暂无有效成绩")).toHaveLength(2);
  const input=screen.getByRole("searchbox");
  fireEvent.change(input,{target:{value:"second"}});
  fireEvent.click(button("全班矩阵"));
  expect(screen.queryByText("甲")).toBeNull();
  expect(screen.getByText("50%")).toBeTruthy();
  expect(screen.getByText("2 人")).toBeTruthy();
  expect((input as HTMLInputElement).value).toBe("second");
  fireEvent.click(button("逐人明细"));
  fireEvent.change(input,{target:{value:"nobody"}});
  expect(screen.getByText(/没有匹配的学生/)).toBeTruthy();
  expect(button("导出全班 CSV").matches(":disabled")).toBe(false);
  expect(fetcher).toHaveBeenCalledTimes(1);
});

it("does not expose class summaries or matrix actions to a student",async()=>{
  vi.stubGlobal("fetch",vi.fn(async()=>json({...report,rows:[report.rows[0]],class_view:false})));
  render(<Grades course={3} staff={false}/>);
  await screen.findByRole("table",{name:"我的成绩"});
  for(const label of ["全班通过率","全班矩阵","逐人明细","导出全班 CSV","乙"])expect(screen.queryByText(label)).toBeNull();
});

it("opens only one inline submission, and clearing filters closes it without a write",async()=>{
  const fetcher=vi.fn(async(url:string,init:RequestInit)=>{
    if(init.method!=="GET") throw new Error("Unexpected write");
    if(url.endsWith("/runs")) return json({language:"cpp",source_code:"code "+url,runs:[]});
    return json([1,2].map(id=>({id,title:"求和",display_name:"甲",username:"first",language:"cpp",
      created_at:"2026-12-14T00:00:00Z",score:0,max_score:5,status:"WA"})));
  });
  vi.stubGlobal("fetch",fetcher);
  render(<Review course={course}/>);
  fireEvent.change(screen.getByLabelText("编程题"),{target:{value:"6"}});
  fireEvent.click(button("筛选"));
  await screen.findByText(/整题重判/);
  fireEvent.click(await screen.findByText("#1"));
  const source=await screen.findByText("code /api/v1/submissions/1/runs");
  expect(button("#1").closest("tr")?.nextElementSibling?.contains(source)).toBe(true);
  fireEvent.click(button("#2"));
  await screen.findByText("code /api/v1/submissions/2/runs");
  expect(screen.queryByText("code /api/v1/submissions/1/runs")).toBeNull();
  expect(button("#1").getAttribute("aria-expanded")).toBe("false");
  fireEvent.click(button("清空"));
  await waitFor(()=>expect(fetcher.mock.calls.at(-1)?.[0]).toBe("/api/v1/courses/3/submissions?"));
  expect(screen.queryByText(/整题重判 ·/)).toBeNull();
  expect(screen.queryByLabelText("提交源码")).toBeNull();
  expect(fetcher.mock.calls.every(([,init])=>init.method==="GET")).toBe(true);
});

it("filters the existing roster without changing TA membership rights",async()=>{
  const fetcher=vi.fn(async()=>json([{id:1,display_name:"老师",username:"prof",role:"teacher"},
    {id:2,display_name:"学生",username:"stu",role:"student"}]));
  vi.stubGlobal("fetch",fetcher);
  render(<ManageCourse course={{...course,role:"ta"}} manageMembers={false} refresh={vi.fn()} back={vi.fn()}/>);
  const search=await screen.findByRole("searchbox",{name:"查找成员"});
  fireEvent.change(search,{target:{value:" PROF "}});
  expect(screen.getByText("老师")).toBeTruthy();
  expect(screen.queryByText("stu")).toBeNull();
  expect(screen.queryByText("归档与删除")).toBeNull();
  expect(screen.queryByText("移除")).toBeNull();
  expect(screen.queryByLabelText("课程角色")).toBeNull();
  fireEvent.change(search,{target:{value:"谁"}});
  expect(screen.getByText("没有匹配的成员。")).toBeTruthy();
  expect(fetcher).toHaveBeenCalledTimes(1);
});

it("preserves a pending whole-problem reason when toggling an individual entry",async()=>{
  const confirm=vi.spyOn(window,"confirm").mockReturnValue(false);
  vi.stubGlobal("fetch",vi.fn(async(url:string)=>url.endsWith("/runs")
    ?json({language:"cpp",source_code:"test",runs:[]})
    :json([{id:5,username:"student",title:"求和",language:"cpp",score:0,status:"WA"}])));
  render(<div className="workspace" onChangeCapture={e=>{
    (e.target as HTMLElement).closest("form:not(.review-filter)")?.setAttribute("data-edited","true");
  }}><Review course={course}/></div>);
  const filter=screen.getByLabelText("编程题");
  fireEvent.change(filter,{target:{value:"6"}});
  fireEvent.click(button("筛选"));
  fireEvent.click(await screen.findByText("整题重判 · 求和"));
  const reason=screen.getByLabelText("重判原因（选填）") as HTMLInputElement;
  fireEvent.change(reason,{target:{value:"替换样例"}});
  fireEvent.click(await screen.findByText("#5"));
  await screen.findByText("test");
  fireEvent.click(button("#5"));
  expect(confirm).not.toHaveBeenCalled();
  fireEvent.change(filter,{target:{value:""}});
  expect(confirm).toHaveBeenCalledTimes(1);
  expect(reason.value).toBe("替换样例");
  expect(reason.isConnected).toBe(true);
});

it("keeps the successful settings receipt through a real course reload, but not a new edit",async()=>{
  let title="原始标题";
  vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit)=>{
    if(url.endsWith("/me"))return json({id:4,global_role:"user",display_name:"助教"});
    if(url.endsWith("/courses"))return json([{...course,role:"ta"}]);
    if(url.endsWith("/members"))return json([]);
    if(url.endsWith("/courses/3")){
      if(init.method==="PATCH"){title=JSON.parse(String(init.body)).title;return json(null)}
      return json({...course,role:"ta",title});
    }
    throw new Error(url);
  }));
  render(<Classroom/>);
  fireEvent.click(await screen.findByText(course.title));
  fireEvent.click(await screen.findByRole("button",{name:"选课与成员"}));
  fireEvent.click(screen.getByText("课程设置"));
  fireEvent.change(screen.getByLabelText("课程名称"),{target:{value:"更新标题"}});
  fireEvent.click(button("保存设置"));
  await screen.findByRole("heading",{name:"更新标题"});
  expect(screen.getByText("课程设置已保存。")).toBeTruthy();
  fireEvent.click(screen.getByText("课程设置"));
  fireEvent.change(screen.getByLabelText("课程名称"),{target:{value:"再改一次"}});
  expect(screen.queryByText("课程设置已保存。")).toBeNull();
});

it("guards a scoped edit outside a classroom without matching unrelated forms",()=>{
  const confirm=vi.spyOn(window,"confirm").mockReturnValue(false);
  const {container}=render(<div><aside/><section><form data-edited="true"/></section></div>);
  expect(canLeaveEditor(container.querySelector("aside")!)).toBe(true);
  expect(canLeaveEditor(container.querySelector("section")!)).toBe(false);
  expect(confirm).toHaveBeenCalledOnce();
});
