import {cleanup,fireEvent,render,screen,waitFor,within} from "@testing-library/react";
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
    if(url.includes("/courses/15/submissions?") || url.endsWith("/members"))return json([]);
    if(url.endsWith("/students"))return json({added:true});
    if(url.endsWith("/exercises/8/testcases"))return json([{id:18,case_no:1,input_bytes:1,output_bytes:1,is_public:false}]);
    if(url.endsWith("/testcases/18") && init.method==="PATCH")return json(null);
    if(url.endsWith("/templates") && init.method==="PUT")return json(null);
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
  fireEvent.click(btn("下一课时"));
  expect(document.activeElement?.textContent).toBe("代码课");
  const language=await screen.findByLabelText("提交语言");
  fireEvent.change(language,{target:{value:"cpp"}});
  fireEvent.click(btn("提交判题"));
  expect(await screen.findByText(/Judging/)).toBeTruthy();
  fireEvent.click(btn("上一课时"));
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
  fireEvent.click(await screen.findByRole("button",{name:"选项课"}));
  await screen.findByText("正文1");
  fireEvent.click(btn("代码课"));
  fireEvent.click(btn("编辑课时 代码课"));
  fireEvent.change(screen.getByLabelText("课时标题"),{target:{value:"改动"}});
  fireEvent.click(btn("返回课程内容"));
  expect(confirm).toHaveBeenCalledTimes(1);
  expect(screen.getByDisplayValue("改动")).toBeTruthy();
  fireEvent.click(btn("保存课时"));
  await waitFor(()=>expect(screen.queryByLabelText("课时标题")).toBeNull());
  expect(await screen.findByText("正文2")).toBeTruthy();
  data.lessons=data.lessons.filter(l=>l.id!==2);
  fireEvent.click(btn("编辑课时 代码课"));
  fireEvent.click(btn("保存课时"));
  fireEvent.click(await screen.findByRole("button",{name:"选项课"}));
  expect(await screen.findByText("正文1")).toBeTruthy();
  expect(screen.queryByRole("button",{name:"代码课"})).toBeNull();
});

it("never shows staff draft selections in preview or after a revision change",async()=>{
  const {data}=await open("teacher");
  fireEvent.click(await screen.findByRole("button",{name:"选项课"}));
  fireEvent.click(await screen.findByRole("radio",{name:"A · 甲"}));
  fireEvent.click(btn("查看学生视图"));
  const radio=await screen.findByRole("radio",{name:"A · 甲"}) as HTMLInputElement;
  expect(radio.checked).toBe(false);
  expect(radio.matches(":disabled")).toBe(true);
  data.choices![0].revision++;
  fireEvent.click(btn("返回教学工作台"));
  await screen.findByRole("button",{name:"编辑课时 选项课"});
  expect((await screen.findByRole("radio",{name:"A · 甲"}) as HTMLInputElement).checked).toBe(false);
});

it("protects unsaved changes when the header logo is used to exit",async()=>{
  const confirm=vi.spyOn(window,"confirm").mockReturnValue(false);
  await open("teacher");
  fireEvent.click(await screen.findByRole("button",{name:"编辑课时 选项课"}));
  fireEvent.change(screen.getByLabelText("课时标题"),{target:{value:"留在本页"}});
  fireEvent.click(screen.getByRole("link",{name:"EduOJ"}));
  expect(screen.getByDisplayValue("留在本页")).toBeTruthy();
  confirm.mockReturnValue(true);
  fireEvent.click(screen.getByRole("link",{name:"EduOJ"}));
  expect(await screen.findByRole("heading",{name:"我的课程"})).toBeTruthy();
});

it.each(["编辑课时 选项课","直接新增课时"])("discards the cancelled %s form, including visibility",async action=>{
  await open("teacher");
  fireEvent.click(await screen.findByRole("button",{name:action}));
  const title=()=>screen.getByLabelText("课时标题") as HTMLInputElement;
  const visible=()=>screen.getByLabelText("课时可见") as HTMLInputElement;
  const saved=[title().value,visible().checked];
  fireEvent.change(title(),{target:{value:"取消的输入"}});
  fireEvent.click(visible());
  vi.spyOn(window,"confirm").mockReturnValue(true);
  fireEvent.click(btn("取消"));
  fireEvent.click(btn(action));
  expect([title().value,visible().checked]).toEqual(saved);
  expect(document.querySelector("form[data-edited]")).toBeNull();
});

it("drops unsaved choice edits and added options when the editor closes", async()=>{
  await open("teacher");
  fireEvent.click(await screen.findByRole("button",{name:"选项课"}));
  fireEvent.click(await screen.findByRole("button",{name:"编辑选择题"}));
  fireEvent.change(screen.getByLabelText("题目名称"),{target:{value:"误改"}});
  fireEvent.click(btn("添加选项"));
  fireEvent.click(btn("关闭编辑"));
  fireEvent.click(btn("编辑选择题"));
  expect((screen.getByLabelText("题目名称") as HTMLInputElement).value).toBe("单选");
  expect(screen.queryByLabelText("选项 C")).toBeNull();
});

it("does not prompt when leaving read-only review filters", async()=>{
  const confirm=vi.spyOn(window,"confirm").mockReturnValue(false);
  await open("teacher");
  fireEvent.click(await screen.findByRole("button",{name:"提交审阅"}));
  fireEvent.change(screen.getByPlaceholderText("姓名或用户名"),{target:{value:"同学"}});
  fireEvent.click(btn("课程内容"));
  expect(confirm).not.toHaveBeenCalled();
  fireEvent.click(btn("选项课"));
  expect(screen.getByText("正文1")).toBeTruthy();
});

it("drops the saved member flag after a successful TA enrollment", async()=>{
  await open("ta");
  fireEvent.click(await screen.findByRole("button",{name:"课程成员"}));
  fireEvent.change(screen.getByLabelText("用户名或邮箱"),{target:{value:"student"}});
  expect(document.querySelector("form[data-edited]")).toBeTruthy();
  fireEvent.click(btn("添加学生"));
  await screen.findByText("学生已添加。");
  expect(document.querySelector("form[data-edited]")).toBeNull();
});

it("stops prompting after an in-place testcase save",async()=>{
  await open("teacher");
  fireEvent.click(await screen.findByRole("button",{name:"代码课"}));
  fireEvent.click(screen.getByText("测试点"));
  fireEvent.change(await screen.findByLabelText(/教学备注/),{target:{value:"提示"}});
  expect(document.querySelector("form[data-edited]")).toBeTruthy();
  fireEvent.click(btn("保存测试点"));
  await screen.findByText("已保存");
  expect(document.querySelector("form[data-edited]")).toBeNull();
});

it("keeps a failed testcase edit dirty and clears only the form saved successfully",async()=>{
  const {fetcher}=await open("teacher");
  fireEvent.click(await screen.findByRole("button",{name:"代码课"}));
  fireEvent.click(screen.getByText("测试点"));
  fireEvent.change(await screen.findByLabelText(/教学备注/),{target:{value:"重试"}});
  fetcher.mockResolvedValueOnce(new Response(JSON.stringify({code:1,message:"保存未完成"}),{status:409}));
  fireEvent.click(btn("保存测试点"));
  await screen.findByText("保存未完成");
  expect(document.querySelector("form[data-edited]")).toBeTruthy();
  fireEvent.click(await screen.findByText("设置语言与起始代码"));
  fireEvent.change(screen.getByLabelText("起始代码"),{target:{value:"print(1)"}});
  expect(document.querySelectorAll("form[data-edited]")).toHaveLength(2);
  fireEvent.click(btn("保存测试点"));
  await screen.findByText("已保存");
  expect(document.querySelectorAll("form[data-edited]")).toHaveLength(1);
  expect(screen.getByLabelText("起始代码").closest("form")?.dataset.edited).toBe("true");
  fireEvent.click(btn("保存语言与模板"));
  await waitFor(()=>expect(document.querySelector("form[data-edited]")).toBeNull());
});

it("lets teachers page through a draft without losing edits or writing to the course",async()=>{
  HTMLDialogElement.prototype.showModal??=function(){this.open=true};
  HTMLDialogElement.prototype.close??=function(){this.open=false};
  const {fetcher}=await open("teacher");
  fireEvent.click(await screen.findByRole("button",{name:"编辑课时 选项课"}));
  fireEvent.change(screen.getByLabelText("课时标题"),{target:{value:"新标题"}});
  fireEvent.change(screen.getByLabelText("Markdown 正文"),{target:{value:"**预览草稿**"}});
  fireEvent.click(btn("预览课时"));
  const preview=within(await screen.findByRole("dialog",{name:"教师课时预览"}));
  expect(preview.getByText("预览草稿").tagName).toBe("STRONG");
  expect(preview.getByRole("button",{name:"上一课时"}).matches(":disabled")).toBe(true);
  fireEvent.click(preview.getByRole("button",{name:"下一课时"}));
  expect(preview.getByText("正文2")).toBeTruthy();
  expect(preview.getByRole("button",{name:"下一课时"}).matches(":disabled")).toBe(true);
  expect(preview.queryByText("测试点")).toBeNull();
  fireEvent.click(preview.getByRole("button",{name:"上一课时"}));
  expect(preview.getByText("新标题")).toBeTruthy();
  fireEvent.click(preview.getByText("返回编辑"));
  expect(screen.getByDisplayValue("**预览草稿**")).toBeTruthy();
  expect(fetcher.mock.calls.every(([,init])=>init.method==="GET")).toBe(true);
});

it("opens the exact saved lesson after a successful save and uses the server response",async()=>{
  HTMLDialogElement.prototype.showModal??=function(){this.open=true};
  HTMLDialogElement.prototype.close??=function(){this.open=false};
  const {fetcher,data}=await open("teacher");
  fireEvent.click(await screen.findByRole("button",{name:"代码课"}));
  fireEvent.click(btn("编辑课时 代码课"));
  fireEvent.change(screen.getByLabelText("Markdown 正文"),{target:{value:"修改后的正文"}});
  data.lessons[0].content_md="服务器保存的正文";
  fireEvent.click(btn("保存并预览"));
  const preview=within(await screen.findByRole("dialog",{name:"教师课时预览"}));
  expect(preview.getByText("服务器保存的正文")).toBeTruthy();
  fireEvent.click(preview.getByRole("button",{name:"返回课程"}));
  expect(screen.queryByLabelText("课时标题")).toBeNull();
  expect(fetcher.mock.calls.filter(([,init])=>init.method==="PUT")).toHaveLength(1);
});

it("uses the student projection for paging and returns to the original teacher selection",async()=>{
  const {data}=await open("teacher");
  fireEvent.click(await screen.findByRole("button",{name:"代码课"}));
  const original=data.lessons;
  data.lessons=data.lessons.filter(item=>item.id===1);
  fireEvent.click(btn("查看学生视图"));
  await screen.findByText("正文1");
  expect(screen.queryByText("正文2")).toBeNull();
  expect(screen.queryByRole("button",{name:"预览已保存课时"})).toBeNull();
  for(const name of ["上一课时","下一课时"])expect(btn(name).matches(":disabled")).toBe(true);
  data.lessons=original;
  fireEvent.click(btn("返回教学工作台"));
  await screen.findByText("正文2");
});
