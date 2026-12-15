import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {MySubmissions} from "./MySubmissions";
import {Chapters} from "./Management";
import {Classroom} from "./Classroom";
import {forgetSession,type Detail} from "./api";

const reply=(data:unknown)=>new Response(JSON.stringify({code:0,data}));
afterEach(()=>{cleanup();forgetSession();vi.unstubAllGlobals()});

it("keeps a student's own code reachable for a hidden question without loading the question",async()=>{
  const urls:string[]=[];
  vi.stubGlobal("fetch",vi.fn(async(path:string)=>{
    urls.push(path);
    if(path.endsWith("/my-submissions"))return reply([{id:32,exercise_id:4,title:null,language:"python3",created_at:"2026-12-12T12:00:00Z",status:"WA",score:0,max_score:100}]);
    if(path.endsWith("/32/runs"))return reply({source_code:"print(42)",runs:[{run_id:41,score:0,max_score:100,status:"WA",cases:[]}]});
    throw new Error(path);
  }));
  render(<MySubmissions course={9}/>);
  expect(await screen.findByText(/题目暂不可见/)).toBeTruthy();
  fireEvent.click(screen.getByRole("button",{name:/查看本人源码/}));
  expect(await screen.findByText("print(42)")).toBeTruthy();
  expect(screen.getByText(/判题 #41/)).toBeTruthy();
  expect(urls).toEqual(["/api/v1/courses/9/my-submissions","/api/v1/submissions/32/runs"]);
});

const detail:Detail={id:9,title:"练习课程",role:"ta",revision:5,status:"draft",learning_open:false,
 chapters:[{id:3,title:"可试听章节",sort_order:2,is_visible:false,is_free_preview:true}],
 lessons:[{id:1,title:"第一课",revision:1,is_visible:false,asset_visible:true,content_md:"示例课件"}],exercises:[]};

it("loads chapter flags and submits course revision without rewriting child flags",async()=>{
  const saved=vi.fn();
  const mock=vi.fn(async (_:string,init:RequestInit)=>{saved(JSON.parse(String(init.body)));return reply({id:3})});
  vi.stubGlobal("fetch",mock);
  render(<Chapters course={detail} refresh={()=>{}}/>);
  fireEvent.click(screen.getByText("编排章节"));
  fireEvent.change(screen.getByLabelText("选择章节"),{target:{value:"3"}});
  expect((screen.getByLabelText("允许整章试看") as HTMLInputElement).checked).toBe(true);
  fireEvent.click(screen.getByLabelText("章节可见"));
  fireEvent.click(screen.getByText("保存章节"));
  await waitFor(()=>expect(saved).toHaveBeenCalledWith({title:"可试听章节",sort_order:2,is_visible:true,is_free_preview:true,course_revision:5}));
});

it("permits staff trials before opening and edits lesson and material visibility separately",async()=>{
 const saved=vi.fn();
 vi.stubGlobal("fetch",vi.fn(async(path:string,init:RequestInit)=>{
  if(path.endsWith("/me"))return reply({id:6,global_role:"user",username:"ta"});
  if(path.endsWith("/courses"))return reply([detail]);
  if(path.endsWith("/lessons/1")){saved(JSON.parse(String(init.body)));return reply({id:1})}
  if(path.endsWith("/courses/9"))return reply({...detail,choices:[{id:8,lesson_id:1,title:"尚未公开的选择题",prompt_md:"试答",type:"single_choice",options:["甲","乙"],correct:[0],max_score:5,is_visible:false,revision:1}]});
  throw new Error(path);
 }));
 render(<Classroom/>);
 fireEvent.click(await screen.findByRole("button",{name:/练习课程/}));
 fireEvent.click(await screen.findByRole("button",{name:"第一课"}));
 expect(await screen.findByRole("button",{name:"试答"})).toBeTruthy();
 fireEvent.click(screen.getByText("编辑课时"));
 fireEvent.click(screen.getByLabelText("课时可见"));
 fireEvent.click(screen.getByLabelText("课件可见"));
 fireEvent.click(screen.getByText("保存课时"));
 await waitFor(()=>expect(saved).toHaveBeenCalledWith(expect.objectContaining({course_revision:5,is_visible:true,asset_visible:false})));
});
