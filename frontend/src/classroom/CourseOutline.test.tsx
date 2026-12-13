import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {Classroom} from "./Classroom";
import {forgetSession, type Detail} from "./api";
import "./test-editor-layout";

const json=(data:unknown)=>new Response(JSON.stringify({code:0,data}));
afterEach(()=>{
  cleanup();
  forgetSession();
  sessionStorage.clear();
  localStorage.clear();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

async function open(role="student") {
  const lesson=(id:number,title:string)=>({id,title,content_md:"正文"+id,is_visible:true,revision:1,sort_order:id});
  const data:Detail={id:15,title:"课程实验",status:"published",role,learning_open:true,
    lessons:[lesson(2,"代码课"),lesson(1,"选项课")],
    choices:[{id:5,lesson_id:1,title:"单选",prompt_md:"请作答",type:"single_choice",options:["甲","乙"],
      partial_credit:false,max_score:5,revision:2,is_visible:true}],
    exercises:[{id:8,lesson_id:2,title:"代码题",prompt_md:"请编程",languages:["python3","cpp"],
      samples:[],time_limit_ms:1000,memory_limit_mb:64,is_visible:true,revision:1}]};
  let reads=0;
  const fetcher=vi.fn(async(url:string,init:RequestInit)=>{
    if(url.endsWith("/me")) return json({id:1,display_name:"测试",global_role:"user"});
    if(url.endsWith("/courses")) return json([data]);
    if(url.endsWith("/courses/15"))return json(data);
    if(url.endsWith("/courses/15?view=student"))return json({...data,role:"student"});
    if(url.endsWith("/lessons/2") && init.method==="PUT")return json({id:2});
    if(url.endsWith("/exercises/8/submissions"))return json({submission_id:123});
    if(url.includes("/submissions/stream"))return json(null);
    if(url.endsWith("/submissions/123"))return json({id:123,status:++reads===1?"Judging":"AC",cases:[]});
    throw new Error(url);
  });
  vi.stubGlobal("fetch",fetcher);
  render(<Classroom/>);
  fireEvent.click(await screen.findByText(data.title));
  return {data,fetcher};
}
const btn=(name:string)=>screen.getByRole("button",{name});
it("renders only the selected lesson and remembers answers, language and an in-flight submission", async()=>{
  const {fetcher}=await open();
  fireEvent.click(await screen.findByRole("radio",{name:"A · 甲"}));
  expect(document.querySelectorAll(".lesson")).toHaveLength(1);
  expect(screen.queryByText("正文2")).toBeNull();
  fireEvent.click(btn("下一课 →"));
  expect(document.activeElement?.textContent).toBe("代码课");
  const language=await screen.findByLabelText("提交语言");
  fireEvent.change(language,{target:{value:"cpp"}});
  fireEvent.click(btn("提交判题"));
  expect(await screen.findByText(/Judging/)).toBeTruthy();
  fireEvent.click(btn("← 上一课"));
  expect((await screen.findByRole("radio",{name:"A · 甲"}) as HTMLInputElement).checked).toBe(true);
  expect(screen.queryByText("正文2")).toBeNull();
  fireEvent.click(btn("代码课"));
  expect(await screen.findByText(/AC/)).toBeTruthy();
  expect((await screen.findByLabelText("提交语言") as HTMLSelectElement).value).toBe("cpp");
  expect(fetcher.mock.calls.filter(([,init])=>init.method==="POST")).toHaveLength(1);
});

it("prompts on a dirty lesson, stays on save, and rejects a stale lesson id",async()=>{
  sessionStorage.setItem("eduoj:lesson:1:15","9999");
  const confirm=vi.spyOn(window,"confirm").mockReturnValue(false);
  const {data}=await open("teacher");
  await screen.findByText("正文1");
  fireEvent.click(btn("代码课"));
  fireEvent.click(btn("编辑课时"));
  fireEvent.change(screen.getByLabelText("课时标题"),{target:{value:"改动"}});
  fireEvent.click(btn("选项课"));
  expect(confirm).toHaveBeenCalledTimes(1);
  expect(screen.getByDisplayValue("改动")).toBeTruthy();
  fireEvent.click(btn("保存课时"));
  await waitFor(()=>expect(screen.queryByLabelText("课时标题")).toBeNull());
  expect(await screen.findByText("正文2")).toBeTruthy();
  data.lessons=data.lessons.filter(l=>l.id!==2);
  fireEvent.click(btn("编辑课时"));
  fireEvent.click(btn("保存课时"));
  expect(await screen.findByText("正文1")).toBeTruthy();
  expect(screen.queryByRole("button",{name:"代码课"})).toBeNull();
});

it("never shows staff draft selections in preview or after a revision change",async()=>{
  const {data}=await open("teacher");
  fireEvent.click(await screen.findByRole("radio",{name:"A · 甲"}));
  fireEvent.click(btn("查看学生视图"));
  const radio=await screen.findByRole("radio",{name:"A · 甲"}) as HTMLInputElement;
  expect(radio.checked).toBe(false);
  expect(radio.matches(":disabled")).toBe(true);
  data.choices![0].revision++;
  fireEvent.click(btn("返回教学工作台"));
  await screen.findByText("编辑课时");
  expect((await screen.findByRole("radio",{name:"A · 甲"}) as HTMLInputElement).checked).toBe(false);
});

it("protects unsaved changes when the header logo is used to exit",async()=>{
  const confirm=vi.spyOn(window,"confirm").mockReturnValue(false);
  await open("teacher");
  fireEvent.click(await screen.findByRole("button",{name:"编辑课时"}));
  fireEvent.change(screen.getByLabelText("课时标题"),{target:{value:"留在本页"}});
  fireEvent.click(screen.getByRole("link",{name:"EduOJ"}));
  expect(screen.getByDisplayValue("留在本页")).toBeTruthy();
  confirm.mockReturnValue(true);
  fireEvent.click(screen.getByRole("link",{name:"EduOJ"}));
  expect(await screen.findByRole("heading",{name:"我的课程"})).toBeTruthy();
});
