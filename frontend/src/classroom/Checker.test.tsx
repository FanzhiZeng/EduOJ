import {beforeEach,afterEach,it,vi,expect} from "vitest";
import {cleanup,fireEvent,screen,render} from "@testing-library/react";
import {ProblemStudio} from "./ProblemStudio";

vi.mock("./CheckerEditor",()=>({default:({value,onChange}:{value:string;onChange:(v:string)=>void})=>
  <textarea aria-label="Checker 源码" value={value} onChange={e=>onChange(e.target.value)}/>}));
const source="int main(){return 0;}";
const custom='#include "testlib.h"\nint main(){return 1;}';
const ok=(data:unknown)=>new Response(JSON.stringify({code:0,data}));
const saved:Record<string,unknown>[]=[];
let failed=false;
const click=(name:string)=>fireEvent.click(screen.getByRole("button",{name}));
const change=(name:string,value:string)=>fireEvent.change(screen.getByLabelText(name),{target:{value}});
beforeEach(()=>{
  HTMLDialogElement.prototype.showModal??=function(){this.open=true};
  HTMLDialogElement.prototype.close??=function(){this.open=false};
  saved.length=0;failed=false;
  vi.stubGlobal("confirm",vi.fn(()=>true));
  vi.stubGlobal("fetch",vi.fn(async(path:string,init:RequestInit)=>{
    if(path==="/api/v1/checker/template")return ok({code:source,templates:[
      {file:"text.cpp",label:"文本比对（默认）",code:source},
      {file:"wcmp.cpp",label:"逐词比对",code:"// tokens"},
      {file:"rcmp6.cpp",label:"浮点误差 10⁻⁶",code:"// numbers"}
    ]});
    if(path==="/api/v1/checker/builds")return ok({id:7});
    if(path==="/api/v1/checker/builds/7")return ok(failed?{status:"CE",message:"checker.cpp:3: error"}:{status:"OK",message:""});
    if(path==="/api/v1/bank/programs"){
      saved.push(JSON.parse(String(init.body)));
      return ok({id:2,revision:1,template_version:1,testcase_version:1});
    }
    throw new Error(path);
  }));
  render(<ProblemStudio close={vi.fn()}/>);
  change("题目名称","多解题");change("题目描述","输出一个合法答案");click("Checker");
});
afterEach(()=>{cleanup();vi.unstubAllGlobals();vi.restoreAllMocks()});

it("preloads the text checker and restores the default without requiring a build",async()=>{
  await screen.findByDisplayValue(source);
  change("Checker 源码",custom);
  click("恢复默认");
  await screen.findByDisplayValue(source);
  click("保存草稿");
  await screen.findByText(/已保存到题库/);
  expect(saved[0].checker_code).toBe(source);
});

it("requires a successful compile of exactly the saved source, independent of starter code",async()=>{
  await screen.findByDisplayValue(source);
  change("Checker 源码",custom);
  click("保存草稿");
  expect(screen.getByRole("alert").textContent).toContain("请先编译");
  click("编译");
  await screen.findByText("编译通过");
  expect(screen.queryByRole("alert")).toBeNull();
  change("Checker 源码",custom+" ");
  click("保存草稿");
  expect(saved).toHaveLength(0);
  click("编译");
  await screen.findByText("编译通过");
  click("测试数据");click("Checker");
  await screen.findByText("编译通过");
  click("保存草稿");
  await screen.findByText(/已保存到题库/);
  expect(saved[0]).toMatchObject({checker_code:custom+" ",starter_codes:{}});
});

it("reports compiler errors without publishing a broken draft",async()=>{
  failed=true;
  await screen.findByDisplayValue(source);
  change("Checker 源码","invalid");
  click("编译");
  await screen.findByText(/checker.cpp:3/);
  click("保存草稿");
  expect(saved).toHaveLength(0);
});

it("switches templates, requires compilation and saves source rather than the template name",async()=>{
  await screen.findByDisplayValue(source);
  change("比对模板","rcmp6.cpp");
  await screen.findByDisplayValue("// numbers");
  click("保存草稿");
  expect(saved).toHaveLength(0);
  click("编译");
  await screen.findByText("编译通过");
  click("验题");
  expect(screen.getByText("浮点误差 10⁻⁶")).toBeTruthy();
  click("保存草稿");
  await screen.findByText(/已保存到题库/);
  expect(saved[0].checker_code).toBe("// numbers");
});

it("leaves a custom checker untouched when template replacement is cancelled",async()=>{
  await screen.findByDisplayValue(source);
  change("Checker 源码",custom);
  vi.mocked(confirm).mockReturnValueOnce(false);
  change("比对模板","wcmp.cpp");
  expect((screen.getByLabelText("Checker 源码") as HTMLTextAreaElement).value).toBe(custom);
  change("比对模板","wcmp.cpp");
  await screen.findByDisplayValue("// tokens");
  click("恢复默认");
  await screen.findByDisplayValue(source);
});

it("keeps the source available for retry after queue timeout",async()=>{
  await screen.findByDisplayValue(source);
  change("比对模板","wcmp.cpp");
  let count=0;
  vi.stubGlobal("fetch",async(path:string)=>{
    if(path.endsWith("/builds"))return ok({id:10});
    if(count++===0)return ok({status:"Pending",delayed:true});
    if(count===2)return ok({status:"SE",message:"编译服务未及时响应，请重新编译。"});
    return ok({status:"OK"});
  });
  click("编译");
  await screen.findByText(/等待已超过 15 秒/);
  await screen.findByText("编译服务未及时响应，请重新编译。",{}, {timeout:3000});
  expect(screen.getByDisplayValue("// tokens")).toBeTruthy();
  click("编译");
  await screen.findByText("编译通过");
});
