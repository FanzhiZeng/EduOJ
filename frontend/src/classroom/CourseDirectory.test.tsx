import {afterEach,expect,it,vi} from "vitest";
import {cleanup,fireEvent,render,screen} from "@testing-library/react";
import {AdminPanel} from "./AdminPanel";

afterEach(()=>{cleanup();vi.unstubAllGlobals();vi.restoreAllMocks()});
const ok=(data:unknown)=>new Response(JSON.stringify({code:0,data}));
const tab=(name:string)=>screen.getByRole("tab",{name});
const button=(name:string)=>screen.getByRole("button",{name});
const user={id:3,username:"teacher_li",display_name:"李老师",is_active:true,global_role:"user"};
const course={id:9,title:"程序设计",slug:"code",teachers:[user],student_count:12,status:"closed",visibility:"private"};

it("links the last teacher conflict to the affected courses and preserves workspace actions",async()=>{
  const queries:URLSearchParams[]=[];
  const open=vi.fn();
  vi.spyOn(window,"confirm").mockReturnValue(true);
  vi.stubGlobal("fetch",vi.fn(async(path:string,init:RequestInit)=>{
    if(init.method==="PATCH")return new Response(JSON.stringify({message:"请先为该教师的课程指派另一名教师"}),{status:409});
    if(path.includes("admin/users?"))return ok({items:[user],page_size:20,total:1,page:1});
    queries.push(new URL(path,"https://example.test").searchParams);
    return ok({items:[course],page_size:20,total:1,page:1});
  }));
  render(<AdminPanel openCourse={open} back={vi.fn()} signedOut={vi.fn()}/>);
  fireEvent.click(await screen.findByRole("button",{name:"停用"}));
  fireEvent.click(await screen.findByRole("button",{name:"查看独自负责的课程"}));
  await screen.findByText("程序设计");
  expect(queries.at(-1)?.get("sole_teacher_id")).toBe("3");
  expect(tab("课程管理").getAttribute("aria-selected")).toBe("true");
  fireEvent.click(button("进入工作台 · 程序设计"));
  expect(open).toHaveBeenCalledWith(9);
  fireEvent.click(button("查看全部课程"));
  await screen.findByText("程序设计");
  expect(queries.at(-1)?.has("sole_teacher_id")).toBe(false);
  fireEvent.change(screen.getByLabelText("搜索课程"),{target:{value:" 李老师 "}});
  fireEvent.change(screen.getByLabelText("课程可见范围"),{target:{value:"private"}});
  await screen.findByText("程序设计");
  expect(queries.at(-1)?.get("visibility")).toBe("private");
  expect(queries.at(-1)?.get("q")).toBe("李老师");
});
