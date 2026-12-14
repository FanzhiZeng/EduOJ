import {afterEach,expect,it,vi} from "vitest";
import {cleanup, fireEvent, render, screen, waitFor} from "@testing-library/react";
import {UserManagement} from "./Management";
import {Classroom} from "./Classroom";
import {forgetSession} from "./api";

afterEach(()=>{
  cleanup();forgetSession();vi.unstubAllGlobals();vi.restoreAllMocks();
  window.history.replaceState(null,"","/");
});
const btn=(name:string)=>screen.getByRole("button",{name});
const ok=(data:unknown)=>new Response(JSON.stringify({code:0,data}));
const admin={id:1,username:"admin",display_name:"Operator",global_role:"admin",is_active:true,password_version:1};

it("confirms only an active user, clears operator input on rejection and discards the receipt",async()=>{
  // jsdom doesn't implement the modal top layer.
  HTMLDialogElement.prototype.showModal ??= function(){this.open=true};
  HTMLDialogElement.prototype.close ??= function(){this.open=false};
  const writes:unknown[]=[];
  const user={...admin,username:"student",id:7,global_role:"user",display_name:"Student",password_version:9};
  vi.stubGlobal("fetch",vi.fn(async(path:string,init:RequestInit)=>{
    if(init.method==="GET")return ok({items:[admin,user,{...user,id:8,username:"disabled",is_active:false}],page:1,page_size:20,total:3});
    writes.push([path,init.method,JSON.parse(String(init.body))]);
    if(writes.length===1)return new Response(JSON.stringify({message:"验证失败"}),{status:403});
    return ok({temporary_password:"ephemeral-fixture-only"});
  }));
  render(<UserManagement/>);
  fireEvent.click(await screen.findByRole("button",{name:"重置密码"}));
  fireEvent.click(btn("取消"));
  expect(writes).toHaveLength(0);
  fireEvent.click(await screen.findByRole("button",{name:"重置密码"}));
  const submit=()=>{
    fireEvent.change(screen.getByLabelText("你的管理员密码"),{target:{value:"operator-fixture"}});
    fireEvent.click(btn("确认重置"));
  };
  submit();
  await screen.findByRole("alert");
  expect((screen.getByLabelText("你的管理员密码") as HTMLInputElement).value).toBe("");
  submit();
  await screen.findByDisplayValue("ephemeral-fixture-only");
  expect(writes[1]).toEqual(["/api/v1/admin/users/7/reset-password","POST",{current_password:"operator-fixture",password_version:9}]);
  fireEvent.click(btn("我已保存，关闭"));
  await waitFor(()=>expect(screen.queryByDisplayValue("ephemeral-fixture-only")).toBeNull());
});

it("requires a new password even if a recovering admin navigates to /status",async()=>{
  window.history.replaceState(null,"","/status");
  vi.stubGlobal("fetch",vi.fn(async()=>ok({...admin,must_change_password:true})));
  render(<Classroom/>);
  await screen.findByRole("heading",{name:"设置新密码"});
  expect(screen.queryByText("集群状态")).toBeNull();
  expect(screen.queryByRole("button",{name:"账号菜单"})).toBeNull();
  expect(btn("保存新密码")).toBeTruthy();
});
