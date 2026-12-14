import {afterEach,beforeEach,it,expect,vi} from "vitest";
import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {Bank,BankPicker,ReferenceActions} from "./Bank";

const where={course:3,lesson:18,courseRevision:11};
const source={id:8,owner:"wang",bank_revision:5,type:"programming",mine:false,ready:true,title:"区间求和",prompt_md:"求和",max_score:100};
const list={total:1,page:1,items:[source]};
const success=(data:unknown)=>new Response(JSON.stringify({code:0,data,message:"ok"}));
const button=(name:string|RegExp)=>screen.getByRole("button",{name});
const posts:unknown[]=[];
beforeEach(()=>{
  posts.length=0;
  vi.stubGlobal("confirm",vi.fn(()=>true));
  vi.stubGlobal("fetch",vi.fn(async(path:string,init:RequestInit)=>{
    if(init.method==="POST"){posts.push([path,JSON.parse(String(init.body))]);return success({id:10})}
    return success(path.endsWith("/8")?source:list);
  }));
  HTMLDialogElement.prototype.showModal??=function(){this.open=true};
  HTMLDialogElement.prototype.close??=function(){this.open=false};
});
afterEach(()=>{cleanup();vi.unstubAllGlobals();vi.restoreAllMocks()});

it("does not offer edits or grants for a shared question",async()=>{
  render(<Bank back={vi.fn()}/>);
  await screen.findByText(source.title);
  expect(screen.queryByText("编辑")).toBeNull();
  expect(screen.queryByText("授权")).toBeNull();
  fireEvent.click(button("查看"));
  await screen.findByText("求和");
  expect(screen.queryByText("引用到课时")).toBeNull();
});
it("posts only identifiers and optimistic versions when adding to a lesson",async()=>{
  const done=vi.fn();
  render(<BankPicker where={where} title="第 1 课" done={done}/>);
  fireEvent.click(button(/从题库添加/));
  fireEvent.click(await screen.findByText("引用到课时"));
  await waitFor(()=>expect(done).toHaveBeenCalledTimes(1));
  expect(posts).toEqual([["/api/v1/courses/3/bank-items",{lesson_id:18,course_revision:11,source_id:8,bank_revision:5,exercise_id:0}]]);
});
it("blocks incomplete tests in the list and preview",async()=>{
  const item={...source,ready:false};
  vi.stubGlobal("fetch",async(path:string)=>success(path.endsWith("/8")?item:{...list,items:[item]}));
  render(<BankPicker where={where} title="测试" done={vi.fn()}/>);
  fireEvent.click(button(/从题库添加/));
  await screen.findByText(source.title);
  expect(button("引用到课时").hasAttribute("disabled")).toBe(true);
  fireEvent.click(button(source.title));
  await screen.findByText("求和");
  expect(button("待补测试数据").hasAttribute("disabled")).toBe(true);
});
it("only upgrades a pin after confirmation",async()=>{
  const refresh=vi.fn();
  render(<ReferenceActions item={{id:40,source_id:8,source_revision:4}} where={where} refresh={refresh}/>);
  vi.mocked(confirm).mockReturnValueOnce(false);
  fireEvent.click(button("检查更新"));
  await waitFor(()=>expect(confirm).toHaveBeenCalledTimes(1));
  expect(posts).toHaveLength(0);
  fireEvent.click(button("检查更新"));
  await waitFor(()=>expect(refresh).toHaveBeenCalledTimes(1));
  expect(posts).toEqual([["/api/v1/courses/3/bank-items",{lesson_id:18,course_revision:11,source_id:8,bank_revision:5,exercise_id:40}]]);
});
it.each(["单选题","多选题"])("saves %s in the bank without a course",async(kind)=>{
  render(<Bank back={vi.fn()}/>);
  fireEvent.click(button(/新建题目/));
  fireEvent.click(button(new RegExp("^"+kind)));
  const fill=(label:string|RegExp,value:string)=>fireEvent.change(screen.getByLabelText(label),{target:{value}});
  fill("题目名称","选项测试");fill(/题干（/,"选择正确答案");
  for(const option of "ABCD")fill("选项 "+option,option);
  fireEvent.click(screen.getByLabelText("A 为正确答案"));
  const multi=kind==="多选题";
  if(multi)fireEvent.click(screen.getByLabelText("B 为正确答案"));
  fireEvent.click(button("保存到题库"));
  await screen.findByText(/题库已更新/);
  expect(posts).toEqual([["/api/v1/bank/choices",expect.objectContaining({type:multi?"multiple_choice":"single_choice",correct:multi?[0,1]:[0]})]]);
});
