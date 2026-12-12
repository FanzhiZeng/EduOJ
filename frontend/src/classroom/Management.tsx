import { useEffect, useState, type FormEvent } from "react";
import { api, explain, type Detail } from "./api";

export function UserManagement(){
 const [query,setQuery]=useState(""),[search,setSearch]=useState(""),[tick,setTick]=useState(0),[error,setError]=useState("");
 const [users,setUsers]=useState<{id:number;username:string;display_name:string;is_active:boolean;global_role:string}[]>([]);
 useEffect(()=>{const ctl=new AbortController();api<typeof users>("/admin/users?q="+encodeURIComponent(search),"GET",undefined,ctl.signal).then(v=>{if(!ctl.signal.aborted)setUsers(v);}).catch(e=>{if(!ctl.signal.aborted)setError(explain(e));});return()=>ctl.abort();},[search,tick]);
 async function toggle(id:number,active:boolean){try{await api("/admin/users/"+id,"PATCH",{is_active:active});setTick(n=>n+1);setError("");}catch(e){setError(explain(e));}}
 return <section className="panel"><h2>用户管理</h2><form onSubmit={e=>{e.preventDefault();setSearch(query.trim());}}><label>查询用户名或邮箱<input value={query} onChange={e=>setQuery(e.target.value)}/></label><button>查询用户</button></form>
 {error&&<p role="alert">{error}</p>}<table><thead><tr><th>用户名</th><th>状态</th><th>操作</th></tr></thead><tbody>{users.map(u=><tr key={u.id}><td>{u.username}</td><td>{u.is_active?"启用":"已停用"}</td>
 <td>{u.global_role==="admin"?"管理员":<button className="quiet" onClick={()=>{if(u.is_active&&!window.confirm("停用 "+u.username+" 并撤销已有会话？"))return;void toggle(u.id,!u.is_active);}}>{u.is_active?"停用":"启用"}</button>}</td></tr>)}</tbody></table></section>;
}
export function CreateCourse(){
  const [msg,setMsg]=useState(""),[busy,setBusy]=useState(false);
  async function create(e:FormEvent<HTMLFormElement>){
    e.preventDefault();const form=e.currentTarget, data=new FormData(form);setBusy(true);setMsg("");
    try{await api("/courses","POST",Object.fromEntries(data));form.reset();setMsg("课程草稿已创建，可返回课程首页查看。");}
    catch(e){setMsg(explain(e));}finally{setBusy(false);}
  }
  return <section className="panel"><h2>创建课程</h2><form onSubmit={create} method="post">
    <label>课程名称<input name="title" required maxLength={160}/></label><label>课程标识<input name="slug" required pattern="[a-z0-9][a-z0-9\-]{1,62}" aria-describedby="slug-help"/></label><small id="slug-help">2–63 位小写字母、数字或连字符</small>
    <label>首位教师的用户名或邮箱<input name="teacher" required/></label><label>课程可见性<select name="visibility"><option value="public">公开</option><option value="private">私有</option></select></label>
    <button disabled={busy}>创建课程草稿</button><p role="status">{msg}</p></form></section>;
}
export function JoinCode({joined}:{joined:(id:number)=>void}){
 const [error,setError]=useState("");
 async function join(e:FormEvent<HTMLFormElement>){e.preventDefault();try{const code=new FormData(e.currentTarget).get("code");const r=await api<{id:number}>("/courses/join-by-code","POST",{code});joined(r.id);}catch(e){setError(explain(e));}}
 return <details className="panel"><summary>使用邀请码加入课程</summary><form onSubmit={join}><label>课程邀请码<input name="code" required maxLength={8} minLength={8}/></label><button>加入</button>{error&&<p role="alert">{error}</p>}</form></details>;
}
type Member={id:number;username:string;display_name:string;role:string};
const names:Record<string,string>={student:"学生",ta:"助教",teacher:"教师"};
export function ManageCourse({course,refresh,back,manageMembers}:{course:Detail;manageMembers:boolean;refresh:()=>void;back:()=>void}){
 const base="/courses/"+course.id;
 const archived=course.status==="archived";
 const [members,setMembers]=useState<Member[]>([]),[msg,setMsg]=useState(""),[tick,setTick]=useState(0),[busy,setBusy]=useState(false);
 useEffect(()=>{if(!manageMembers)return;const c=new AbortController();api<Member[]>(base+"/members","GET",undefined,c.signal).then(v=>{if(!c.signal.aborted)setMembers(v);}).catch(e=>{if(!c.signal.aborted)setMsg(explain(e));});return()=>c.abort();},[base,tick,manageMembers]);
 async function change(path:string,method:string,body?:unknown,finish?:()=>void){setBusy(true);setMsg("");try{await api(base+path,method,body);setTick(n=>n+1);finish?.();}catch(e){setMsg(explain(e));}finally{setBusy(false);}}
 return <div className="panel"><h2>{manageMembers?"成员与课程设置":"课程设置"}</h2><p role="alert">{msg}</p>
 {manageMembers&&<>
 {!archived && <form onSubmit={e=>{e.preventDefault();const d=new FormData(e.currentTarget);void change("/members","PUT",Object.fromEntries(d));}}>
 <label>用户名或邮箱<input name="login" required/></label><label>课程角色<select name="role">{Object.entries(names).map(([k,v])=><option key={k} value={k}>{v}</option>)}</select></label><button disabled={busy}>添加或更新成员</button></form>}
 <table><thead><tr><th>成员</th><th>用户名</th><th>角色</th>{!archived && <th>操作</th>}</tr></thead><tbody>{members.map(m=><tr key={m.id}><td>{m.display_name}</td><td>{m.username}</td><td>{names[m.role]}</td>{!archived && <td><button disabled={busy} onClick={()=>{if(window.confirm("从本课程移除 "+m.username+"？"))void change("/members/"+m.id,"DELETE");}}>移除</button></td>}</tr>)}</tbody></table></>}
 {!archived && <>{manageMembers&&<h3>课程设置</h3>}<form onSubmit={e=>{e.preventDefault();void change("","PATCH",Object.fromEntries(new FormData(e.currentTarget)),refresh);}}>
 <label>课程名称<input name="title" defaultValue={course.title} required/></label><label>简介<textarea name="description" defaultValue={course.description}/></label>
 <label>可见性<select name="visibility" defaultValue={course.visibility}><option value="public">公开</option><option value="private">私有</option></select></label>
 <label>邀请码<select name="invite"><option value="keep">保持当前设置</option><option value="rotate">生成新的邀请码</option><option value="off">关闭邀请码</option></select></label>
 <p>当前邀请码：{course.join_code||"未启用"}</p><button disabled={busy}>保存设置</button></form></>}
 {manageMembers && <>{!archived && <button className="quiet" disabled={busy} onClick={()=>{if(window.confirm("归档后学生将无法继续进入这门课程。确认归档？"))void change("/archive","POST",{},back);}}>归档课程</button>} <button className="quiet" disabled={busy} onClick={()=>{if(window.prompt("请输入课程名称以确认删除："+course.title)===course.title)void change("","DELETE",undefined,back);}}>删除课程</button></>}</div>;
}
export function Chapters({course,refresh}:{course:Detail;refresh:()=>void}){
 const [error,setError]=useState("");
 async function save(e:FormEvent<HTMLFormElement>){e.preventDefault();const d=new FormData(e.currentTarget);const key=d.get("chapter");
 try{await api("/courses/"+course.id+"/chapters"+(key?"/"+key:""),key?"PUT":"POST",{title:d.get("title"),sort_order:Number(d.get("sort_order"))});refresh();}catch(e){setError(explain(e));}}
 return <details className="panel"><summary>编排章节</summary><form onSubmit={save}><label>章节<select name="chapter"><option value="">新增章节</option>{course.chapters?.map(c=><option key={c.id} value={c.id}>{c.title}</option>)}</select></label>
 <label>章节名称<input name="title" required maxLength={160}/></label><label>排序号<input name="sort_order" type="number" defaultValue="0"/></label><button>保存章节</button>{error&&<p role="alert">{error}</p>}</form></details>;
}
