import { useEffect, useState, type FormEvent } from "react";
import {CoverPicker} from "./CourseCover";
import { api, explain, type Detail } from "./api";
export { UserManagement } from "./UserManagement";

export function CreateCourse({onCreated}:{onCreated?:(title:string)=>void}={}){
  const [reset,setReset]=useState(0);
  const [msg,setMsg]=useState(""),[busy,setBusy]=useState(false);
  async function create(e:FormEvent<HTMLFormElement>){
    e.preventDefault();const form=e.currentTarget, data=new FormData(form);setBusy(true);setMsg("");
    try{await api("/courses","POST",Object.fromEntries(data));form.reset();setReset(n=>n+1);setMsg(onCreated?"":"课程已创建，学习入口默认关闭。");onCreated?.(String(data.get("title")));}
    catch(e){setMsg(explain(e));}finally{setBusy(false);}
  }
  return <section className="panel"><h2>创建课程</h2><form onSubmit={create} method="post">
    <label>课程名称<input name="title" required maxLength={160}/></label><label>课程标识<input name="slug" required pattern="[a-z0-9][a-z0-9\-]{1,62}" aria-describedby="slug-help"/></label><small id="slug-help">2–63 位小写字母、数字或连字符</small>
    <label>首位教师的用户名或邮箱<input name="teacher" required/></label><Enrollment key={reset}/>
    <button disabled={busy}>{onCreated?"确认创建":"创建课程"}</button><p role="status">{msg}</p></form></section>;
}
export function JoinCode({joined,expanded=false}:{joined:(id:number)=>void;expanded?:boolean}){
 const [error,setError]=useState("");
 async function join(e:FormEvent<HTMLFormElement>){e.preventDefault();try{const code=new FormData(e.currentTarget).get("code");const r=await api<{id:number}>("/courses/join-by-code","POST",{code});joined(r.id);}catch(e){setError(explain(e));}}
 return <details className="panel" open={expanded}><summary>使用邀请码加入课程</summary><form onSubmit={join}><label>课程邀请码<input name="code" required maxLength={8} minLength={8}/></label><button>加入</button>{error&&<p role="alert">{error}</p>}</form></details>;
}
type Member={id:number;username:string;display_name:string;role:string};
const names:Record<string,string>={student:"学生",ta:"助教",teacher:"教师"};

function Enrollment({course}:{course?:Detail}){
  const [visibility,setVisibility]=useState(course?.visibility??"private");
  const [mode,setMode]=useState(course?.enrollment_mode??"manual");
  return <>
    <label>课程展示
      <select name="visibility" value={visibility} onChange={e=>{
        const scope=e.target.value as "private"|"public";
        setVisibility(scope);
        if(scope==="private"&&mode==="self")setMode("manual");
      }}>
        <option value="private">私有</option>
        <option value="public">公开</option>
      </select>
    </label>
    <label>加入方式
      <select name="enrollment_mode" value={mode} onChange={e=>setMode(e.target.value as typeof mode)}>
        <option value="manual">仅手动添加</option>
        <option value="invite">凭码加入</option>
        {visibility==="public"&&<option value="self">自助选课</option>}
      </select>
    </label>
    <small>{visibility==="private"?"私有课不在课程广场展示。":"访客可在课程广场看到课程简介。"}学习入口单独控制。</small>
    {mode==="invite"&&(course?.join_code
      ? <><p>当前邀请码　<code>{course.join_code}</code></p>
          <label><input type="checkbox" name="rotate_code"/> 更换邀请码，保存后旧码失效</label></>
      : <small>保存后生成邀请码。</small>)}
    {mode!=="invite"&&course?.join_code&&<p role="status">保存后当前邀请码失效。</p>}
  </>;
}

export function ManageCourse({course,refresh,back,manageMembers,notice="",section}:{
  section?:"members"|"info"|"enroll";course:Detail;manageMembers:boolean;refresh:(notice?:string)=>void;back:()=>void;notice?:string
}){
  const [cover,setCover]=useState<string>();
  const [coverLoading,setCoverLoading]=useState(false);
  const [title,setTitle]=useState(course.title);
  useEffect(()=>{setTitle(course.title);setCover(undefined);setCoverLoading(false)},[course.id,course.title,course.revision]);
  const roster=!section||section==="members";
  const basic=!section||section==="info";
  const enrollment=!section||section==="enroll";
  const base="/courses/"+course.id;
  const archived=Boolean(course.archived_at)||course.status==="archived";
  const [members,setMembers]=useState<Member[]>(),[tick,setTick]=useState(0);
  const [query,setQuery]=useState("");
  const text=query.trim().toLowerCase();
  const visible=members?.filter(m=>(m.display_name+" "+m.username).toLowerCase().includes(text));
  const [msg,setMsg]=useState(notice),[error,setError]=useState(""),[busy,setBusy]=useState(false);
  useEffect(()=>{
    if(!roster)return;
    const c=new AbortController();
    api<Member[]>(base+"/members","GET",undefined,c.signal)
      .then(v=>{if(!c.signal.aborted)setMembers(v)})
      .catch(e=>{if(!c.signal.aborted)setError(explain(e))});
    return ()=>c.abort();
  },[base,tick,roster]);

  async function change(path:string,method:string,body:unknown,finish:(result:{added?:boolean})=>void){
    setBusy(true);setMsg("");setError("");
    try{
      const result=await api<{added?:boolean}>(base+path,method,body);
      finish(result??{});
    }catch(e){setError(explain(e))}finally{setBusy(false)}
  }
  function saveMember(e:FormEvent<HTMLFormElement>){
    e.preventDefault();
    const form=e.currentTarget,data=new FormData(form);
    const login=String(data.get("login")).trim();
    if(!login){setError("请填写用户名或邮箱");return}
    if(manageMembers){
      void change("/members","PUT",{login,role:data.get("role")},()=>{form.reset();setTick(n=>n+1);refresh("成员已更新。")});
    }else{
      void change("/students","POST",{login},result=>{
        setTick(n=>n+1);form.reset();
        setMsg(result.added?"学生已添加。":"该用户已在本课，角色未改变。");
      });
    }
  }
  function settings(e:FormEvent<HTMLFormElement>){
    e.preventDefault();
    if(coverLoading||busy)return;
    const data=new FormData(e.currentTarget);
    void change("","PATCH",{cover_jpeg:cover,title:course.title,description:course.description??"",visibility:course.visibility,enrollment_mode:course.enrollment_mode,
      ...Object.fromEntries(data),rotate_code:data.has("rotate_code"),revision:course.revision},()=>refresh("课程设置已保存。"));
  }
  function toggleArchive(){
    const tip=archived?"确认解除归档？将恢复原学习入口，仅允许手动添加学生。旧邀请码不会恢复。":"归档后学生可复习和查分，不能再提交。停止招生并废止邀请码。确认归档？";
    if(window.confirm(tip))void change(archived?"/restore":"/archive","POST",{revision:course.revision},()=>refresh());
  }
  return <section className="panel course-admin" onChangeCapture={()=>setMsg("")}>
    <h2>{section==="info"?"基本信息":section==="enroll"?"选课与展示":section?"课程成员":"选课与成员"}</h2>
    {error&&<p role="alert">{error} <button className="quiet" onClick={()=>refresh()}>刷新课程</button></p>}
    {msg&&<p role="status">{msg}</p>}
    {roster&&<>
    {!archived&&<form className="member-add" aria-label="成员操作" onSubmit={saveMember} method="post">
      <label>用户名或邮箱<input name="login" required/></label>
      {manageMembers?<label>课程角色<select name="role">{Object.entries(names).map(([k,v])=><option key={k} value={k}>{v}</option>)}</select></label>
        :<small>仅能添加新学生，已有成员的角色将保持不变。</small>}
      <button disabled={busy}>{manageMembers?"添加或更新成员":"添加学生"}</button>
    </form>}
    {members && members.length>0 && <div className="roster-search">
      <label>查找成员<input type="search" value={query} placeholder="姓名或用户名"
        onChange={e=>setQuery(e.target.value)}/></label>
      <span role="status">{text?"匹配 "+visible?.length+" 人":"共 "+members.length+" 人"}</span>
    </div>}
    {!members&&!error&&<p role="status">正在读取成员名单…</p>}
    {visible?.length===0 && <p>{text?"没有匹配的成员。":"暂无课程成员。"}</p>}
    {!!visible?.length && <div className="roster-scroll" role="region" aria-label="本课成员名单" tabIndex={0}>
      <table><thead><tr><th scope="col">成员</th><th scope="col">用户名</th><th scope="col">角色</th>{manageMembers&&!archived&&<th scope="col">操作</th>}</tr></thead>
        <tbody>{visible.map(m=><tr key={m.id}>
          <th scope="row">{m.display_name}</th><td>{m.username}</td><td>{names[m.role]}</td>
          {manageMembers&&!archived&&<td><button className="quiet" disabled={busy} onClick={()=>{
            if(window.confirm("从本课程移除 "+m.username+"？"))void change("/members/"+m.id,"DELETE",undefined,()=>{setTick(n=>n+1);refresh("成员已移除。")})
          }}>移除</button></td>}
        </tr>)}</tbody>
      </table>
    </div>}
    </>}
    {archived&&!roster&&<p>{basic?course.description||"暂无简介":"归档期间停止招生，邀请码已失效。"}</p>}
    {!archived&&(basic||enrollment)&&<details className="course-settings" open={!!section}>
      <summary>课程设置</summary>
      <form key={course.revision} data-edited={cover!==undefined?"true":undefined} onSubmit={settings} aria-label="课程设置" method="post">
        {basic&&<div className="dt-basic">
          <div><label>课程名称<input name="title" value={title} onChange={e=>setTitle(e.target.value)} required maxLength={160}/></label>
          <label>简介<textarea rows={6} name="description" defaultValue={course.description}/></label>
          </div>
          <CoverPicker course={{...course,title}} value={cover} loading={coverLoading} setLoading={setCoverLoading}
            setValue={value=>{setCover(value);setMsg("");setError("")}}/>
        </div>}
        {enrollment&&<Enrollment course={course}/>}
        <button disabled={busy||coverLoading}>保存设置</button>
      </form>
    </details>}
    {basic&&manageMembers&&<details className="course-life">
      <summary>{archived?"解除归档与删除":"归档与删除"}</summary>
      <div>
      <button className="quiet" disabled={busy} onClick={toggleArchive}>{archived?"解除归档":"归档课程"}</button>
      <button className="quiet" disabled={busy} onClick={()=>{
        if(window.prompt("请输入课程名称以确认删除："+course.title)===course.title)void change("","DELETE",undefined,back)
      }}>删除课程</button>
      </div>
    </details>}
  </section>;
}
export function Chapters({course,refresh}:{course:Detail;refresh:()=>void}){
  const [error,setError]=useState(""),[key,select]=useState(""),[busy,setBusy]=useState(false);
  const selected=course.chapters?.find(c=>String(c.id)===key);
  async function save(e:FormEvent<HTMLFormElement>){
    e.preventDefault();setError("");setBusy(true);
    const d=new FormData(e.currentTarget);
    try{
      await api("/courses/"+course.id+"/chapters"+(key?"/"+key:""),key?"PUT":"POST",{
        title:d.get("title"),sort_order:Number(d.get("sort_order")),is_visible:d.has("visible"),
        is_free_preview:d.has("preview"),course_revision:course.revision
      });
      refresh();
    }catch(e){setError(explain(e))}finally{setBusy(false)}
  }
  return <details className="panel"><summary>编排章节</summary>
    <label>选择章节<select value={key} onChange={e=>select(e.target.value)}>
      <option value="">新增章节</option>
      {course.chapters?.map(c=><option key={c.id} value={c.id}>{c.title}</option>)}
    </select></label>
    <form aria-label="章节设置" key={`${key}-${course.revision}-${course.chapters?.length}`} onSubmit={save}>
      <label>章节名称<input name="title" required maxLength={160} defaultValue={selected?.title}/></label>
      <label>排序号<input name="sort_order" type="number" defaultValue={selected?.sort_order??0}/></label>
      <label><input name="visible" type="checkbox" defaultChecked={selected?.is_visible}/> 章节可见</label>
      <label><input name="preview" type="checkbox" defaultChecked={selected?.is_free_preview}/> 允许整章试看</label>
      <small>隐藏章节会保留下面每个课时和习题的可见性设置。试看仅开放可见的课件。</small>
      <button disabled={busy}>保存章节</button>{error&&<p role="alert">{error} <button type="button" className="quiet" onClick={refresh}>刷新课程</button></p>}
    </form>
  </details>;
}
