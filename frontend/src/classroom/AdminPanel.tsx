import { useState, type FormEvent, type KeyboardEvent } from "react";
import { AuditLog } from "./AuditLog";
import { JudgeQueue } from "./JudgeQueue";
import { UserManagement } from "./Management";
import { CourseDirectory, type SoleTeacher } from "./CourseDirectory";
import { api, explain, type Account } from "./api";

const sections = ["用户管理", "课程管理", "判题排查", "操作审计", "修改密码"] as const;

export function AdminPanel({signedOut,back,openCourse,active=true}:{
  signedOut:()=>void;back:()=>void;openCourse:(id:number)=>void;active?:boolean
}) {
  const [teacher,setTeacher]=useState<SoleTeacher>();
  const [selected,setSelected]=useState(0);
  function navigate(event:KeyboardEvent<HTMLButtonElement>,index:number) {
    const n=sections.length;
    const next=event.key==="Home"?0:event.key==="End"?n-1:
      event.key==="ArrowRight"?(index+1)%n:event.key==="ArrowLeft"?(index+n-1)%n:undefined;
    if(next===undefined)return;
    event.preventDefault();
    document.getElementById("admin-tab-"+next)?.focus();
  }
  return <main className="account-page admin-page">
    <div className="admin-title">
      <h1>管理员后台</h1>
      <button className="quiet" onClick={back}>返回课程</button>
    </div>
    <div role="tablist" aria-label="后台功能" className="admin-tabs">
      {sections.map((name,i)=><button type="button" role="tab" key={name} className="quiet"
        id={"admin-tab-"+i} aria-controls={"admin-panel-"+i} aria-selected={i===selected} tabIndex={i===selected?0:-1}
        onKeyDown={e=>navigate(e,i)} onFocus={()=>setSelected(i)} onClick={()=>setSelected(i)}>
        {name}
      </button>)}
    </div>
    <div role="tabpanel" id="admin-panel-0" aria-labelledby="admin-tab-0" hidden={selected!==0}>
      <UserManagement findCourses={u=>{setTeacher({id:u.id,username:u.username});setSelected(1)}}/>
    </div>
    <div role="tabpanel" id="admin-panel-1" aria-labelledby="admin-tab-1" hidden={selected!==1}>
      <CourseDirectory active={active&&selected===1} open={openCourse} teacher={teacher} clearTeacher={()=>setTeacher(undefined)}/>
    </div>
    <div role="tabpanel" id="admin-panel-2" aria-labelledby="admin-tab-2" hidden={selected!==2}>
      <JudgeQueue active={active&&selected===2}/>
    </div>
    <div role="tabpanel" id="admin-panel-3" aria-labelledby="admin-tab-3" hidden={selected!==3}>
      {active&&selected===3&&<AuditLog/>}
    </div>
    <div role="tabpanel" id="admin-panel-4" aria-labelledby="admin-tab-4" hidden={selected!==4}>
      {selected===4&&<PasswordForm signedOut={signedOut} admin/>}
    </div>
  </main>;
}

export function Profile({user,updated,signedOut}:{user:Account;updated:(name:string)=>void;signedOut:()=>void}) {
  const [name,setName]=useState(user.display_name);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const [notice,setNotice]=useState("");
  async function save(event:FormEvent<HTMLFormElement>){
    event.preventDefault();
    if (busy || !name.trim()) return;
    setError("");setNotice("");setBusy(true);
    try {
      const result=await api<Account>("/me","PATCH",{display_name:name.trim()});
      updated(result.display_name);
      setName(result.display_name);
      setNotice("显示名称已保存。");
    } catch(e){setError(explain(e))}
    finally{setBusy(false)}
  }
  return <main className="account-page profile-page">
    <h1>个人中心</h1>
    <section className="panel">
      <h2>个人资料</h2>
      <p>登录用户名　<strong>{user.username}</strong></p>
      <form method="post" onSubmit={save}>
        <label htmlFor="profile-name">显示名称</label>
        <input id="profile-name" name="display_name" autoComplete="nickname" required disabled={busy}
          value={name} onChange={e=>{setName(e.target.value);setError("");setNotice("")}}/>
        <small>课程成员名单和成绩簿使用这个名字，最多 80 个字符。</small>
        <button disabled={busy||!name.trim()||name.trim()===user.display_name}>{busy?"正在保存…":"保存资料"}</button>
        {notice&&<p role="status">{notice}</p>}
        {error&&<p role="alert">{error}</p>}
      </form>
    </section>
    <PasswordForm signedOut={signedOut} username={user.username}/>
  </main>;
}

export function PasswordForm({ signedOut, admin=false,username }: { signedOut: () => void; admin?:boolean; username?:string }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function change(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const fields = new FormData(form);
    if (fields.get("new_password") !== fields.get("confirm")) {
      setError("两次输入的新密码不一致。");
      return;
    }
    const length=new TextEncoder().encode(String(fields.get("new_password"))).length;
    if(length<12||length>72) {setError("新密码需为 12–72 字节。");return}
    if(fields.get("new_password")===fields.get("current_password")){setError("新密码需与当前密码不同。");return}
    setBusy(true);
    setError("");
    try {
      await api(admin?"/admin/password":"/me/password", "POST", {
        current_password: fields.get("current_password"), new_password: fields.get("new_password"),
      });
      form.reset();
      signedOut();
    } catch (e) { setError(explain(e)); } finally { setBusy(false); }
  }
  return <section className="panel"><h2 id="password-heading">{admin?"修改管理员密码":"修改密码"}</h2>
    <form method="post" aria-labelledby="password-heading" onSubmit={change}>
      {username&&<input type="hidden" name="username" autoComplete="username" value={username}/>}
      <label htmlFor="admin-current">当前密码</label>
      <input required id="admin-current" name="current_password" type="password" autoComplete="current-password"/>
      <label htmlFor="admin-new">新密码</label>
      <input required id="admin-new" name="new_password" type="password" autoComplete="new-password" aria-describedby="admin-password-hint"/>
      <small id="admin-password-hint">12–72 字节。修改后，所有设备都需要用新密码重新登录。</small>
      <label htmlFor="admin-confirm">确认新密码</label>
      <input required id="admin-confirm" name="confirm" type="password" autoComplete="new-password"/>
      {error && <p role="alert">{error}</p>}
      <button disabled={busy}>{busy ? "正在保存…" : "保存新密码"}</button>
    </form></section>;
}
