import {cleanup,fireEvent,render,screen,waitFor,within} from "@testing-library/react";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {Classroom} from "./Classroom";
import {forgetSession,type Detail} from "./api";
import "./test-editor-layout";

const button=(name:string|RegExp)=>screen.getByRole("button",{name});
const json=(data:unknown,status=200)=>new Response(JSON.stringify({code:status===200?0:1,data,message:"课程已更新"}),{status});
function chapter(id:number,title:string,visible=true){
 return {id,title,sort_order:id*10,is_visible:visible,is_free_preview:false}
}
function lesson(id:number,title:string,ch:number,visible=true){
 return {id,title,chapter_id:ch,content_md:"正文"+id,content_type:"markdown" as const,sort_order:id*10,
    is_visible:visible,asset_visible:true,effective_visible:visible,revision:1}
}
function example(role="teacher"):Detail{
 return {id:26,title:"章节测试",role,learning_open:true,status:"published",visibility:"private",enrollment_mode:"manual",
    revision:5,chapters:[chapter(1,"入门"),chapter(2,"Chapter 2 循环"),chapter(3,"空章节")],
    lessons:[lesson(2,"输出",1),lesson(1,"输入",1),lesson(3,"循环",2)],exercises:[],choices:[]};
}
type Write=(url:string,body:Record<string,unknown>)=>Response;
async function open(data:Detail,write?:Write,studentView?:()=>Response|Promise<Response>){
 const fetcher=vi.fn(async(url:string,init:RequestInit)=>{
   if(init.method!=="GET"){
     if(!write)throw Error("Unexpected write");
     return write(url,JSON.parse(String(init.body)));
   }
   if(url.endsWith("/me"))return json({id:7,display_name:"小林",global_role:"user"});
   if(url.endsWith("/courses"))return json([data]);
   if(url.endsWith("/courses/26"))return json(data);
   if(url.endsWith("/courses/26?view=student"))return studentView?studentView():json({...data,role:"student"});
   if(url.includes("/bank?"))return json({total:1,page:1,items:[{id:51,type:"single_choice",title:"题库题",ready:true,bank_revision:2}]});
   throw Error(url)
 });
 vi.stubGlobal("fetch",fetcher);
 render(<Classroom/>);
 fireEvent.click(await screen.findByText("章节测试"));
 return fetcher;
}
beforeEach(()=>{
 HTMLDialogElement.prototype.showModal??=function(){this.open=true};
 HTMLDialogElement.prototype.close??=function(){this.open=false};
 vi.spyOn(window,"confirm").mockReturnValue(true);
});
afterEach(()=>{cleanup();forgetSession();vi.unstubAllGlobals();vi.restoreAllMocks();sessionStorage.clear();localStorage.clear()});

it("stops paging at both chapter boundaries and restores only an authorized reading position",async()=>{
 const data=example("student");
 await open(data);
 await screen.findByText("正文1");
 expect(screen.queryByText("空章节")).toBeNull();
 expect(button("上一课时").matches(":disabled")).toBe(true);
 fireEvent.click(button("下一课时"));
 expect(button("下一课时").matches(":disabled")).toBe(true);
 expect(screen.getByText("2 / 2")).toBeTruthy();
 expect(screen.queryByText("正文3")).toBeNull();
 fireEvent.click(button(/Chapter 2 循环/));
 fireEvent.click(button("循环"));
 expect(screen.getByText("1 / 1")).toBeTruthy();
 for(const name of ["上一课时","下一课时"])expect(button(name).matches(":disabled")).toBe(true);
 expect(localStorage.getItem("eduoj:lesson:7:26")).toBe("3");
 cleanup();sessionStorage.clear();
 await open(data);await screen.findByText("正文3");
 expect(button("循环").getAttribute("aria-current")).toBe("step");
 cleanup();sessionStorage.clear();
 data.lessons=data.lessons.filter(l=>l.id!==3);
 await open(data);await screen.findByText("正文1");
 expect(screen.queryByText(/Chapter 2/)).toBeNull();
 expect(localStorage.getItem("eduoj:lesson:7:26")).toBe("1");
});

it("focuses a chapter, appends to it and never redirects hidden chapter preview to another chapter",async()=>{
 const data=example();data.chapters![1].is_visible=false;
 const fetcher=await open(data);
 fireEvent.click(await screen.findByRole("button",{name:/只看本章 Chapter/}));
 expect(screen.queryByText("输入")).toBeNull();
 fireEvent.click(button("预览本章（学生视角）"));
 expect(screen.getByText(/本章已隐藏/)).toBeTruthy();
 expect(fetcher.mock.calls.some(([url])=>url.includes("view=student"))).toBe(false);
 fireEvent.click(button("在本章新增课时"));
 expect((screen.getByLabelText("所属章节") as HTMLSelectElement).value).toBe("2");
 expect((screen.getByLabelText("课时排序号") as HTMLInputElement).value).toBe("40");
 fireEvent.click(button("取消"));fireEvent.click(button("返回全部章节"));
 expect(button("输入")).toBeTruthy();
});

it("requests a default chapter only on save and keeps the first-lesson draft after a conflict",async()=>{
 const data=example();data.chapters=[];data.lessons=[];
 const writes:unknown[]=[];
 await open(data,(url,body)=>{writes.push([url,body]);return json(null,409)});
 await screen.findByText("从第一章开始");
 expect(button("添加章节")).toBeTruthy();
 fireEvent.click(button("直接新增课时"));
 expect(writes).toHaveLength(0);
 fireEvent.change(screen.getByLabelText("课时标题"),{target:{value:"我的首课"}});
 fireEvent.change(screen.getByLabelText("Markdown 正文"),{target:{value:"新内容"}});
 fireEvent.click(button("保存课时"));
 await screen.findByRole("alert");
 expect(writes).toEqual([["/api/v1/courses/26/lessons",expect.objectContaining({create_default_chapter:true,chapter_id:null,sort_order:10,course_revision:5,is_visible:false})]]);
 expect(screen.getByDisplayValue("我的首课")).toBeTruthy();
});

it("keeps the lesson draft when binding a question and uses the fresh course revision",async()=>{
 const data=example();
 const writes:unknown[]=[];
 await open(data,(url,body)=>{
   writes.push([url,body]);
   if(url.endsWith("bank-items")){data.revision=6;return json({id:55})}
   return json({id:1});
 });
 fireEvent.click(await screen.findByRole("button",{name:"编辑课时 输入"}));
 const title=screen.getByLabelText("课时标题");
 fireEvent.change(title,{target:{value:"草稿不丢失"}});
 fireEvent.change(screen.getByLabelText("所属章节"),{target:{value:"2"}});
 fireEvent.change(screen.getByLabelText("所属章节"),{target:{value:"1"}});
 expect((screen.getByLabelText("课时排序号") as HTMLInputElement).value).toBe("10");
 fireEvent.click(await screen.findByRole("button",{name:/从题库添加/}));
 const dlg=within(await screen.findByRole("dialog"));
 fireEvent.submit(dlg.getByRole("search"));
 expect(writes).toHaveLength(0);
 fireEvent.click(await dlg.findByRole("button",{name:"引用到课时"}));
 await screen.findByText(/习题已引用/);
 expect(screen.getByDisplayValue("草稿不丢失")).toBe(title);
 fireEvent.click(button("保存课时"));
 await waitFor(()=>expect(writes).toHaveLength(2));
 expect(writes[1]).toEqual(["/api/v1/courses/26/lessons/1",expect.objectContaining({title:"草稿不丢失",course_revision:6,revision:1})]);
});

it("switches the current teacher preview to saved student content and back without losing the draft",async()=>{
 const data=example();
 const student={...data,role:"student",lessons:[lesson(1,"输入",1),lesson(3,"循环",2)]};
 const fetcher=await open(data,undefined,()=>json(student));
 fireEvent.click(await screen.findByRole("button",{name:"编辑课时 输入"}));
 fireEvent.change(screen.getByLabelText("Markdown 正文"),{target:{value:"仅教师可见的草稿"}});
 fireEvent.click(button("预览课时"));
 const dlg=within(await screen.findByRole("dialog",{name:"教师课时预览"}));
 expect(dlg.getByText("仅教师可见的草稿")).toBeTruthy();
 fireEvent.click(dlg.getByRole("button",{name:"学生预览"}));
 expect(dlg.queryByText("仅教师可见的草稿")).toBeNull();
 expect(await dlg.findByText("正文1")).toBeTruthy();
 expect(dlg.getByText("1 / 1")).toBeTruthy();
 expect(dlg.getByRole("button",{name:"下一课时"}).matches(":disabled")).toBe(true);
 fireEvent.click(dlg.getByRole("button",{name:"返回教师预览"}));
 expect(dlg.getByText("仅教师可见的草稿")).toBeTruthy();
 fireEvent.click(dlg.getByRole("button",{name:"返回编辑"}));
 expect(screen.getByDisplayValue("仅教师可见的草稿")).toBeTruthy();
 expect(fetcher.mock.calls.every(([,init])=>init.method==="GET")).toBe(true);
});

it("uses the paged lesson and never substitutes another lesson or stale data when access changes",async()=>{
 const data=example();
 let available=true;
 await open(data,undefined,()=>json({...data,role:"student",lessons:available?data.lessons:[lesson(1,"输入",1)]}));
 fireEvent.click((await screen.findAllByRole("button",{name:"预览"}))[0]);
 const dlg=within(await screen.findByRole("dialog"));
 fireEvent.click(dlg.getByRole("button",{name:"下一课时"}));
 fireEvent.click(dlg.getByRole("button",{name:"学生预览"}));
 expect(await dlg.findByText("正文2")).toBeTruthy();
 fireEvent.click(dlg.getByRole("button",{name:"返回教师预览"}));
 available=false;
 fireEvent.click(dlg.getByRole("button",{name:"学生预览"}));
 expect(dlg.queryByText("正文2")).toBeNull();
 expect(await dlg.findByText("此课时对学生不可见。")).toBeTruthy();
 expect(dlg.queryByText("正文1")).toBeNull();
 expect(dlg.queryByRole("navigation")).toBeNull();
});

it("keeps a new lesson local when checking student visibility",async()=>{
 const data=example();data.chapters=[];data.lessons=[];
 const fetcher=await open(data);
 fireEvent.click(await screen.findByRole("button",{name:"直接新增课时"}));
 fireEvent.change(screen.getByLabelText("课时标题"),{target:{value:"不应进入学生预览"}});
 fireEvent.click(button("预览课时"));
 const dlg=within(await screen.findByRole("dialog"));
 fireEvent.click(dlg.getByRole("button",{name:"学生预览"}));
 expect(dlg.getByText(/新课时尚未保存/)).toBeTruthy();
 expect(dlg.queryByText("不应进入学生预览")).toBeNull();
 expect(fetcher.mock.calls.some(([url])=>url.includes("view=student"))).toBe(false);
});

it("keeps the student chapter number in scoped preview even after empty and hidden chapters",async()=>{
 const data=example();
 data.chapters=[chapter(4,"隐藏序章",false),chapter(3,"空章节"),chapter(1,"第一章 基础"),chapter(2,"条件与循环"),chapter(5,"Chapter 3 实战")];
 data.lessons.push(lesson(4,"教师草稿",4),lesson(5,"实践",5),lesson(6,"条件",2),{...lesson(7,"旧课时",0),chapter_id:undefined});
 const student={...data,role:"student",chapters:data.chapters.filter(c=>c.is_visible),lessons:data.lessons.filter(l=>l.chapter_id!==4)};
 await open(data,undefined,()=>json(student));
 fireEvent.click(await screen.findByRole("button",{name:"只看本章 条件与循环"}));
 fireEvent.click(button("预览本章（学生视角）"));
 expect(await screen.findByRole("button",{name:/第 2 章\s+条件与循环/})).toBeTruthy();
 expect(document.querySelector(".chapter-path")?.textContent).toMatch(/第 2 章\s+条件与循环/);
 expect(screen.queryByText("旧课时")).toBeNull();
 expect(screen.getByText("1 / 2")).toBeTruthy();
 fireEvent.click(button("下一课时"));
 expect(button("下一课时").matches(":disabled")).toBe(true);
});

it("keeps a failed student load separate from the teacher draft and allows retry",async()=>{
 const data=example();
 let failed=true;
 await open(data,undefined,()=>failed?json(null,503):json({...data,role:"student"}));
 fireEvent.click(await screen.findByRole("button",{name:"编辑课时 输入"}));
 fireEvent.change(screen.getByLabelText("Markdown 正文"),{target:{value:"断网前的草稿"}});
 fireEvent.click(button("预览课时"));
 const dlg=within(await screen.findByRole("dialog"));
 fireEvent.click(dlg.getByRole("button",{name:"学生预览"}));
 await dlg.findByRole("alert");
 expect(dlg.queryByText("断网前的草稿")).toBeNull();
 failed=false;
 fireEvent.click(dlg.getByRole("button",{name:"重试"}));
 expect(await dlg.findByText("正文1")).toBeTruthy();
 fireEvent.click(dlg.getByRole("button",{name:"返回编辑"}));
 expect(screen.getByDisplayValue("断网前的草稿")).toBeTruthy();
});
