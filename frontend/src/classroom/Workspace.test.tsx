import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {Classroom} from "./Classroom";
import {forgetSession} from "./api";

afterEach(()=>{cleanup();forgetSession();vi.unstubAllGlobals()});
const json=(data:unknown,status=200)=>new Response(JSON.stringify({code:status===200?0:1,message:"权限已变更",data}),{status});
const course={id:7,role:"ta",title:"课程七",learning_open:true,status:"published",visibility:"private",revision:1,
  chapters:[{id:1,title:"第二章",is_visible:false}],
  lessons:[{id:2,title:"讲义",chapter_id:1,revision:1,content_md:"隐藏的正文",is_visible:true,asset_visible:true,effective_visible:false}],
  exercises:[],choices:[]};
const student={...course,role:"student",chapters:[],
 lessons:[{id:4,title:"公开课时",revision:1,content_md:"学生可读",is_visible:true,asset_visible:true,effective_visible:true}],
 choices:[{id:5,lesson_id:4,title:"选择题一",prompt_md:"选择",type:"single_choice",max_score:10,revision:1,options:["A","B"],is_visible:true}],
 exercises:[{id:7,lesson_id:4,title:"编程题一",prompt_md:"求和",max_score:20,samples:[],is_visible:true,time_limit_ms:1000,memory_limit_mb:128}]};

it.each(["user","admin"])("renders a read-only student projection for %s and restores staff controls",async role=>{
 const fetcher=vi.fn(async (url:string,init:RequestInit)=>{
  if(init.method!=="GET")throw new Error("unexpected write");
  if(url.endsWith("/me"))return json({id:1,global_role:role,display_name:"老师"});
  if(url.endsWith("/courses"))return json([course]);
  if(url.endsWith("/courses/7"))return json(course);
  if(url.endsWith("/courses/7?view=student"))return json(student);
  throw new Error(url);
 });
 vi.stubGlobal("fetch",fetcher);
 render(<Classroom/>);
 fireEvent.click(await screen.findByText("课程七"));
 expect(await screen.findByText(/章节「第二章」已隐藏/)).toBeTruthy();
 fireEvent.click(screen.getByText("查看学生视图"));
 expect(await screen.findByText("学生可读")).toBeTruthy();
 expect(await screen.findByText("选择题一")).toBeTruthy();
 expect(screen.getByText("编程题一")).toBeTruthy();
 for(const name of ["隐藏的正文","测试点","我的作答记录","提交判题","提交答案","我的提交","开始授课","关闭学习入口","选课与成员","编辑课时","成绩簿","提交审阅"]){
  expect(screen.queryByText(name)).toBeNull();
 }
 expect((screen.getAllByRole("radio")[0] as HTMLInputElement).matches(":disabled")).toBe(true);
 fireEvent.click(screen.getByText("返回教学工作台"));
 expect(await screen.findByText("编辑课时")).toBeTruthy();
 expect(fetcher.mock.calls.filter(([,init])=>init.method!=="GET")).toHaveLength(0);
});

it("recovers from a revoked role without retaining the old teacher workspace",async()=>{
 let revoked=false;
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>{
  if(url.endsWith("/me"))return json({id:1,global_role:"user"});
  if(url.endsWith("/courses"))return json([course]);
  if(url.endsWith("?view=student")){revoked=true;return json(null,404)}
  return json(revoked?{...student,learning_open:false,lessons:[],exercises:[],choices:[]}:course);
 }));
 render(<Classroom/>);
 fireEvent.click(await screen.findByText("课程七"));
 fireEvent.click(await screen.findByText("查看学生视图"));
 expect(await screen.findByRole("alert")).toBeTruthy();
 fireEvent.click(screen.getByText("返回教学工作台"));
 await waitFor(()=>expect(screen.getByText("尚未开课")).toBeTruthy());
 expect(screen.queryByText("选课与成员")).toBeNull();
 expect(screen.queryByText("隐藏的正文")).toBeNull();
 expect(screen.getByText("我的提交")).toBeTruthy();
});
