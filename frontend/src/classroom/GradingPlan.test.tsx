import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { GradingPlan } from "./GradingPlan";
import { Grades } from "./Grades";
import { forgetSession, type Detail } from "./api";

afterEach(()=>{cleanup();forgetSession();vi.unstubAllGlobals()});

const detail:Detail={id:4,title:"课程",status:"published",role:"teacher",revision:6,lessons:[],
  exercises:[{id:7,title:"求和",lesson_id:1,time_limit_ms:1000,memory_limit_mb:128,prompt_md:"",samples:[],
    purpose:"practice",max_score:10,revision:3,effective_visible:true}],
  choices:[{id:8,title:"数列",lesson_id:1,type:"single_choice",partial_credit:false,options:["A","B"],is_visible:false,
    prompt_md:"",purpose:"graded",max_score:20,revision:1,effective_visible:false}]};
const preview={preview_token:"signed",impact:{before:{purpose:"practice",max_score:10},after:{purpose:"graded",max_score:30,included:true},
  old_max_total:0,new_max_total:30,has_submissions:true,affected_students:1,examples:[{before:5,after:15}]}};
function json(data:unknown){return new Response(JSON.stringify({code:0,data}))}

it("invalidates a previous preview and saves only the confirmed version with a reason",async()=>{
  const refresh=vi.fn();
  const fetcher=vi.fn(async (url:string,init:RequestInit)=>json(url.endsWith("/preview")?preview:init.method));
  vi.stubGlobal("fetch",fetcher);
  render(<GradingPlan detail={detail} teacher refresh={refresh}/>);
  fireEvent.click(screen.getByText("计分方案"));
  fireEvent.change(screen.getByLabelText("选择习题"),{target:{value:"7"}});
  fireEvent.change(screen.getByLabelText("习题用途"),{target:{value:"graded"}});
  const max=screen.getByLabelText("习题满分");
  fireEvent.change(max,{target:{value:"30"}});
  fireEvent.click(screen.getByText("预览影响"));
  expect(await screen.findByText("课程满分 0 → 30 分")).toBeTruthy();
  expect(screen.getByText(/5 → 15/)).toBeTruthy();
  fireEvent.change(max,{target:{value:"31"}});
  expect(screen.queryByText("确认保存方案")).toBeNull();
  fireEvent.change(max,{target:{value:"30"}});
  fireEvent.click(screen.getByText("预览影响"));
  const reason=await screen.findByLabelText(/修改原因/);
  fireEvent.change(reason,{target:{value:"  "}});
  fireEvent.click(screen.getByText("确认保存方案"));
  expect(screen.getByRole("alert").textContent).toContain("请填写");
  fireEvent.change(reason,{target:{value:"期末调整"}});
  fireEvent.click(screen.getByText("确认保存方案"));
  await waitFor(()=>expect(refresh).toHaveBeenCalledOnce());
  expect(fetcher.mock.calls.map(([url,init])=>[url,init.method])).toEqual([
    ["/api/v1/exercises/7/grading/preview","POST"],["/api/v1/exercises/7/grading/preview","POST"],["/api/v1/exercises/7/grading","PATCH"]]);
  expect(JSON.parse(String(fetcher.mock.calls[2][1].body))).toEqual({purpose:"graded",max_score:30,reason:"期末调整",preview_token:"signed",revision:3,course_revision:6});
});

it("limits the TA to practice maximum changes and recovers from stale plans",async()=>{
  const refresh=vi.fn();
  vi.stubGlobal("fetch",vi.fn(async()=>new Response(JSON.stringify({code:1,message:"题目已更新"}),{status:409})));
  render(<GradingPlan detail={detail} teacher={false} refresh={refresh}/>);
  fireEvent.click(screen.getByText("查看计分方案与调整练习满分"));
  expect(screen.queryByLabelText("习题用途")).toBeNull();
  expect(screen.queryByLabelText("习题满分")).toBeNull();
  expect(screen.getByText(/上级已隐藏/)).toBeTruthy();
  fireEvent.change(screen.getByLabelText("选择习题"),{target:{value:"7"}});
  fireEvent.change(screen.getByLabelText("习题满分"),{target:{value:"15"}});
  fireEvent.click(screen.getByText("预览影响"));
  fireEvent.click(await screen.findByText("刷新课程"));
  expect(refresh).toHaveBeenCalledOnce();
});

it("keeps practice scores visible without a fictitious class average",async()=>{
  vi.stubGlobal("fetch",vi.fn(async()=>json({class_view:true,max_total:0,exercises:[{id:7,title:"求和",max_score:10,included:false}],
    rows:[{user_id:1,display_name:"学生",username:"student",total:0,scores:{7:9}}],pass_rates:{7:0}})));
  render(<Grades course={4} staff/>);
  expect(await screen.findByText(/尚无计分作业/)).toBeTruthy();
  expect(screen.getByText("9")).toBeTruthy();
  expect(screen.queryByText("班级平均分")).toBeNull();
  expect(screen.queryByText("计分方案")).toBeNull();
});
