import { Pages } from "./Pages";
import { useLoad } from "./useLoad";
import { useEffect, useLayoutEffect, useRef, useState, type FormEvent } from "react";
import { api, ApiError, explain } from "./api";

type ManagedUser = {
  reset_status:"none"|"pending"|"expired";
  id:number; username:string; display_name:string; is_active:boolean;
  global_role:string; password_version:number;
};

function PasswordReset({target,close}:{target:ManagedUser;close:(refresh:boolean)=>void}) {
  const dialog=useRef<HTMLDialogElement>(null);
  const attempted=useRef(false);
  const done=useRef<HTMLButtonElement>(null);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const [password,setPassword]=useState("");
  useLayoutEffect(()=>{
    const el=dialog.current!;
    el.showModal();
    return ()=>el.close();
  },[]);
  useEffect(()=>{if(password)done.current?.focus()},[password]);
  async function submit(event:FormEvent<HTMLFormElement>){
    event.preventDefault();
    if(busy||password)return;
    attempted.current=true;
    const form=event.currentTarget;
    const current=new FormData(form).get("current_password");
    form.reset();
    setBusy(true);
    setError("");
    try {
      const result=await api<{temporary_password:string}>("/admin/users/"+target.id+"/reset-password","POST",{
        current_password:current,password_version:target.password_version
      });
      setPassword(result.temporary_password);
    } catch(e) {
      setError(e instanceof ApiError && e.status<500 ? explain(e) : "未能确认重置结果，请关闭窗口并刷新列表后再试。");
    } finally {setBusy(false)}
  }
  return <dialog ref={dialog} aria-labelledby="reset-title" className="reset-dialog"
    onCancel={e=>{e.preventDefault();if(!busy&&!password)close(attempted.current)}}>
    <h2 id="reset-title">{password?"临时密码已生成":"重置用户密码"}</h2>
    <p>账号 <strong>{target.username}</strong>（{target.display_name}）</p>
    {password ? <>
      <p>请通过私密渠道交给本人。临时密码 24 小时内有效，登录后必须修改。关闭后无法再次查看。</p>
      <label htmlFor="temporary-password">临时密码</label>
      <input id="temporary-password" readOnly spellCheck={false} autoComplete="off" value={password}
        onFocus={e=>e.target.select()}/>
      <div className="reset-actions"><button ref={done} onClick={()=>close(true)}>我已保存，关闭</button></div>
    </> : <form method="post" aria-labelledby="reset-title" onSubmit={submit}>
      <p>该用户的旧密码和所有登录会话将立即失效。确认后会显示一份临时密码。</p>
      <label htmlFor="operator-password">你的管理员密码</label>
      <input id="operator-password" name="current_password" type="password" required autoComplete="current-password" disabled={busy}/>
      {error&&<p role="alert">{error}</p>}
      <div className="reset-actions">
        <button className="quiet" type="button" onClick={()=>close(attempted.current)} disabled={busy}>取消</button>
        <button disabled={busy}>{busy?"正在重置…":"确认重置"}</button>
      </div>
    </form>}
  </dialog>;
}

type ResetEntry = {
  id:number; actor:string|null; status:"ended"|"pending"|"expired";
  created_at:string; expires_at:string; ended_at:string|null;
};
type Directory = {items:ManagedUser[]; total:number; page:number; page_size:number};
type History = {items:ResetEntry[]; total:number; page:number};
const initial={q:"",status:"",reset:"",page:1,pageSize:20};
const labels={ended:"已结束",pending:"待改密",expired:"已过期"};
const dateFormat=new Intl.DateTimeFormat("zh-CN",{dateStyle:"short",timeStyle:"short"});

function ResetHistory({user,close}:{user:ManagedUser;close:()=>void}) {
  const ref=useRef<HTMLDialogElement>(null);
  const [page,setPage]=useState(1);
  const [retry,setRetry]=useState(0);
  const {data,error}=useLoad<History>("/admin/users/"+user.id+"/password-resets?page="+page,retry);
  useLayoutEffect(()=>{
    const el=ref.current!;
    el.showModal();
    return ()=>el.close();
  },[]);
  return <dialog ref={ref} className="reset-dialog dir-history" aria-labelledby="history-title"
    onCancel={e=>{e.preventDefault();close()}}>
    <div className="admin-title">
      <h2 id="history-title">密码重置记录</h2>
      <button type="button" className="quiet" onClick={close}>关闭</button>
    </div>
    <p>{user.display_name} · {user.username}</p>
    {error ? <p role="alert">{error} <button className="quiet" onClick={()=>setRetry(n=>n+1)}>重试</button></p>
      : !data ? <p role="status">正在读取记录…</p>
      : !data.total ? <p>暂无密码重置记录。</p>
      : <>
        <ol>{data.items.map(item=><li key={item.id}>
          <div><strong>{item.actor??"控制机恢复"}</strong>
            <span className={"dir-state "+item.status}>{labels[item.status]}</span></div>
          <small>重置于 <time dateTime={item.created_at}>{dateFormat.format(new Date(item.created_at))}</time>
            {" · "}{item.ended_at?"结束于":"到期于"} {dateFormat.format(new Date(item.ended_at??item.expires_at))}</small>
        </li>)}</ol>
        <small>用户修改密码或再次重置后，上一条记录会显示为「已结束」。</small>
        <Pages page={data.page??page} total={data.total} size={10} go={setPage}/>
      </>}
  </dialog>;
}

export function UserManagement({findCourses}:{findCourses?:(u:ManagedUser)=>void}={}){
  const [blocked,setBlocked]=useState<ManagedUser>();
  const [filter,setFilter]=useState(initial);
  const [query,setQuery]=useState("");
  const [tick,setTick]=useState(0);
  const [error,setError]=useState("");
  const [busy,setBusy]=useState(false);
  const [target,setTarget]=useState<ManagedUser>();
  const [history,setHistory]=useState<ManagedUser>();
  const params=new URLSearchParams({q:filter.q,status:filter.status,reset:filter.reset,
    page:String(filter.page),page_size:String(filter.pageSize)});
  const result=useLoad<Directory>("/admin/users?"+params,tick);
  const data=result.data;
  const loading=!data&&!result.error;
  function reload(){
    setFilter(previous=>previous===filter&&data?{...previous,page:data.page}:previous);
    setTick(n=>n+1);
  }
  function apply(changes:Partial<typeof initial>){
    setError("");
    setBlocked(undefined);
    setFilter({...filter,q:query.trim(),page:1,...changes});
    setTick(n=>n+1);
  }
  async function toggle(u:ManagedUser){
    if(busy || (u.is_active&&!window.confirm("停用 "+u.username+" 并撤销已有会话？")))return;
    setBusy(true);setError("");setBlocked(undefined);
    try {
      await api("/admin/users/"+u.id,"PATCH",{is_active:!u.is_active});
      reload();
    } catch(e){
      if(u.is_active && e instanceof ApiError && e.status===409)setBlocked(u);
      setError(explain(e));
    }
    finally{setBusy(false)}
  }
  return <section className="panel directory">
    <div className="dir-heading">
      <h2>用户管理</h2>
      <small aria-live="polite">{data&&"共 "+data.total+" 人"}</small>
    </div>
    <form className="dir-filters" role="search" aria-label="查找平台用户"
      onSubmit={e=>{e.preventDefault();apply({})}}>
      <input aria-label="搜索用户" type="search" placeholder="姓名、用户名或邮箱" value={query}
        onChange={e=>setQuery(e.target.value)}/>
      <select aria-label="账号状态" value={filter.status} onChange={e=>apply({status:e.target.value})}>
        <option value="">全部账号</option>
        <option value="active">已启用</option>
        <option value="disabled">已停用</option>
      </select>
      <select aria-label="临时密码状态" value={filter.reset} onChange={e=>apply({reset:e.target.value})}>
        <option value="">全部密码状态</option>
        <option value="pending">待改密</option>
        <option value="expired">临时密码已过期</option>
        <option value="none">无临时密码</option>
      </select>
      <button type="submit">查询</button>
    </form>
    {error&&<p role="alert">{error} {blocked&&findCourses&&<button className="quiet"
      onClick={()=>findCourses(blocked)}>查看独自负责的课程</button>}</p>}
    {result.error ? <p role="alert">{result.error} <button className="quiet" onClick={()=>setTick(n=>n+1)}>重试</button></p>
      : loading ? <p role="status">正在查询用户…</p>
      : data && (!data.items.length ? <div className="dir-empty">
          <p>没有符合条件的用户。</p>
          <button className="quiet" onClick={()=>{setQuery("");apply(initial)}}>清除筛选</button>
        </div> : <>
        <table aria-label="平台用户" className="user-table">
          <thead><tr><th scope="col">用户</th><th scope="col">账号状态</th><th scope="col">操作</th></tr></thead>
          <tbody>{data.items.map(u=><tr key={u.id}>
            <th scope="row"><strong>{u.display_name||u.username}</strong>
              {u.display_name!==u.username&&<small>{u.username}</small>}
              {u.global_role==="admin"&&u.display_name!=="平台管理员"&&<small>平台管理员</small>}
            </th>
            <td><span className={"dir-state "+(u.is_active?"enabled":"disabled")}>{u.is_active?"已启用":"已停用"}</span>
              {u.reset_status==="pending"&&<small className="dir-pending">待改密</small>}
              {u.reset_status==="expired"&&<small className="dir-expired">临时密码已过期</small>}
            </td>
            <td><div className="user-actions">
              <button type="button" className="quiet" aria-haspopup="dialog" onClick={()=>setHistory(u)}>重置记录</button>
              {u.global_role==="user"&&<>
                {u.is_active&&<button className="quiet" aria-haspopup="dialog" disabled={busy}
                  onClick={()=>setTarget(u)}>重置密码</button>}
                <button className={"quiet"+(u.is_active?" deactivate":"")} disabled={busy}
                  onClick={()=>void toggle(u)}>{u.is_active?"停用":"启用"}</button>
              </>}
            </div></td>
          </tr>)}</tbody>
        </table>
        <div className="dir-footer">
          <select aria-label="每页人数" value={filter.pageSize} onChange={e=>apply({pageSize:Number(e.target.value)})}>
            {[10,20,50].map(n=><option key={n} value={n}>每页 {n} 人</option>)}
          </select>
          <Pages page={data.page} total={data.total} size={data.page_size}
            go={page=>apply({page,q:filter.q})}/>
        </div>
      </>)}
    {target&&<PasswordReset target={target} close={refresh=>{setTarget(undefined);if(refresh){setError("");reload()}}}/>}
    {history&&<ResetHistory user={history} close={()=>setHistory(undefined)}/>}
  </section>;
}
