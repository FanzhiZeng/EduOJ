import { lazy, Suspense, useEffect, useState, type FormEvent } from "react";
import { Testcases } from "./Testcases";
import { AdminPanel } from "./AdminPanel";
import Markdown from "react-markdown";
import { Account, api, ApiError, Course, Detail, explain, Grade, forgetSession, login, logout, register, Verdict } from "./api";
import { binary } from "./api";
import { ManageCourse, JoinCode, Chapters } from "./Management";
import type { Format } from "./Courseware";
const ChoiceEditor=lazy(()=>import("./Choices").then(m=>({default:m.ChoiceEditor})));
const ChoiceProblem=lazy(()=>import("./Choices").then(m=>({default:m.ChoiceProblem})));
const FileReaderView=lazy(()=>import("./Courseware").then(m=>({default:m.FileLesson})));
const Slides=lazy(()=>import("./Slides"));
const formatNames:Record<Format,string>={markdown:"Markdown",slide_md:"Markdown 幻灯片",docx:"Word 文档",slide_pdf:"PDF 幻灯片",slide_pptx:"PowerPoint 幻灯片"};
import "./classroom.css";

function useLoad<T>(path: string, revision = 0) {
  const [state, set] = useState<{key:string; data?:T; error?:string}>({key:""});
  const key = path + ":" + revision;
  useEffect(() => {
    const controller = new AbortController();
    api<T>(path,"GET",undefined,controller.signal).then(data => {
      if (!controller.signal.aborted) set({key,data});
    }).catch(e => { if (!controller.signal.aborted) set({key,error:explain(e)}); });
    return () => controller.abort();
  },[key,path]);
  return state.key === key ? state : {key};
}

function Login({ success }: {success:(u:Account)=>void}) {
  const [signup, setSignup] = useState(false), [busy,setBusy] = useState(false), [error,setError] = useState("");
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault(); if (busy) return;
    const data = new FormData(event.currentTarget);
    const name = String(data.get("username")), password = String(data.get("password"));
    setBusy(true); setError("");
    try {
      if (signup) await register(name,String(data.get("email")),password);
      success(await login(name,password));
    } catch (e) { setError(explain(e)); } finally { setBusy(false); }
  }
  return <main className="entry"><div className="panel"><h1>{signup?"创建学习账号":"登录 EduOJ"}</h1>
    <form key={String(signup)} method="post" onSubmit={submit}>
      <label htmlFor="username">{signup?"用户名":"用户名或邮箱"}</label>
      <input id="username" name="username" autoComplete="username" autoCapitalize="none" spellCheck={false} required
        pattern={signup?"[a-z0-9_][a-z0-9_\\-]{2,31}":undefined} />
      {signup && <><small>3–32 位小写字母、数字、下划线或连字符</small><label htmlFor="email">邮箱</label><input required type="email" id="email" name="email" autoComplete="email" /></>}
      <label htmlFor="password">密码</label><input required minLength={signup?8:undefined} id="password" name="password" type="password" autoComplete={signup?"new-password":"current-password"} />
      {signup && <small>8–72 字节</small>}
      {error && <p role="alert">{error}</p>}
      <button disabled={busy}>{busy?"正在处理…":signup?"注册并登录":"登录"}</button>
    </form><button className="quiet" disabled={busy} onClick={()=>{setSignup(!signup);setError("");}}>{signup?"返回登录":"创建账号"}</button></div></main>;
}

function Submission({ exercise, archived, canEdit }: {exercise:Detail["exercises"][number];archived:boolean;canEdit:boolean}) {
  const [code,setCode]=useState(""), [sid,setSid]=useState<number>(), [result,setResult]=useState<Verdict>();
  const [busy,setBusy]=useState(false), [error,setError]=useState(""), [retry,setRetry]=useState(0);
  useEffect(()=>{
    if (!sid) return;
    const ctl=new AbortController(); let timer: ReturnType<typeof setTimeout>;
    async function poll(){
      try {
        const r=await api<Verdict>("/submissions/"+sid,"GET",undefined,ctl.signal);
        if (ctl.signal.aborted) return; setResult(r);
        if (r.status==="Pending" || r.status==="Judging") timer=setTimeout(poll,900);
      } catch(e){ if(!ctl.signal.aborted) setError(explain(e)); }
    }
    void poll(); return ()=>{ctl.abort();clearTimeout(timer);};
  },[sid,retry]);
  async function submit(e:FormEvent){
    e.preventDefault(); if(busy) return; setBusy(true);setError("");
    try{const r=await api<{submission_id:number}>("/exercises/"+exercise.id+"/submissions","POST",{language:"python3",source_code:code});setResult(undefined);setSid(r.submission_id);}
    catch(err){setError(explain(err));}finally{setBusy(false);}
  }
  return <article className="problem"><h3>{exercise.title}</h3><Markdown skipHtml>{exercise.prompt_md}</Markdown>
    <p className="meta">Python 3 · {exercise.time_limit_ms} ms · {exercise.memory_limit_mb} MiB</p>
    {exercise.samples.map((s,i)=><div className="samples" key={i}><div><strong>样例输入</strong><pre>{s.input}</pre></div><div><strong>样例输出</strong><pre>{s.output}</pre></div></div>)}
    <Testcases exercise={exercise.id} edit={canEdit}/>
    {!archived && <form method="post" onSubmit={submit}><label htmlFor={"code-"+exercise.id}>Python 代码</label><textarea id={"code-"+exercise.id} name="source_code" required spellCheck={false} value={code} onChange={e=>setCode(e.target.value)} rows={7}/>
      <button disabled={busy}>{busy?"正在提交…":"提交判题"}</button></form>}
    {error && <p role="alert">{error} {sid && <button className="quiet" onClick={()=>{setError("");setRetry(n=>n+1);}}>刷新结果</button>}</p>}
    {sid && <div aria-live="polite" className="verdict"><strong>提交 #{sid}</strong> · {result?.status??"Pending"}{result?.score!=null && " · "+result.score+" 分"}
      {result?.cases.map(c=><p key={c.case_no}>测试点 {c.case_no}　{c.status}　{c.time_ms} ms　{c.memory_kb} KiB{c.note && <small>　教学备注：{c.note}</small>}</p>)}</div>}
  </article>;
}

function Grades({ course }: {course:number}) {
  const [revision,setRevision]=useState(0);
  const {data,error}=useLoad<Grade[]>("/courses/"+course+"/gradebook",revision);
  return <div className="panel"><h2>成绩簿</h2><button className="quiet" onClick={()=>setRevision(n=>n+1)}>刷新成绩</button>
    {error && <p role="alert">{error}</p>}
    {data?.length ? <table><thead><tr><th>学生</th><th>题目</th><th>最高分</th></tr></thead><tbody>{data.map(g=><tr key={g.user_id+"-"+g.exercise_id}><td>{g.student}</td><td>{g.title}</td><td>{g.score}</td></tr>)}</tbody></table>:<p>{data?"暂无已评成绩":"正在读取…"}</p>}</div>;
}

function LessonEditor({course,lesson,chapters,done}:{course:number;chapters?:Detail["chapters"];lesson?:Detail["lessons"][number];done:()=>void}){
  const [open,setOpen]=useState(false),[error,setError]=useState(""),[busy,setBusy]=useState(false);
  const [title,setTitle]=useState(lesson?.title??""),[markdown,setMarkdown]=useState(lesson?.content_md??"");
  const [published,setPublished]=useState(lesson?.is_published??false);
  const [kind,setKind]=useState<Format>(lesson?.content_type??"markdown"),[asset,setAsset]=useState(lesson?.asset_id??null);
  const [file,setFile]=useState<File>(),[preview,setPreview]=useState(lesson?.is_free_preview??false);
  const extension=kind==="docx"?".docx":kind==="slide_pdf"?".pdf":".pptx";
  const textKind=kind==="markdown"||kind==="slide_md";
  async function save(event:FormEvent){
    event.preventDefault();setBusy(true);setError("");
    const fields=new FormData(event.currentTarget as HTMLFormElement);
    const path="/courses/"+course+"/lessons"+(lesson?"/"+lesson.id:"");
    try{
      let assetId=textKind?null:asset;
      if(!textKind && file){
        if(!file.name.toLowerCase().endsWith(extension))throw new ApiError(400,"请选择 "+extension+" 文件");
        if(file.size>30*1024*1024)throw new ApiError(413,"单文件上限为 30 MiB");
        const r=await binary("/courses/"+course+"/assets?name="+encodeURIComponent(file.name),{method:"POST",body:file,headers:{"Content-Type":file.type||"application/octet-stream"}});
        const uploaded=(await r.json()).data;
        if(uploaded.content_type!==kind)throw new ApiError(400,"请选择与课时格式相符的文件");
        assetId=uploaded.id;setAsset(uploaded.id);setFile(undefined);
      }
      await api(path,lesson?"PUT":"POST",{title,content_md:textKind?markdown:"",is_published:published,revision:lesson?.revision??0,
        content_type:kind,asset_id:assetId,is_free_preview:preview,chapter_id:Number(fields.get("chapter"))||null,sort_order:Number(fields.get("order"))});
      setOpen(false);done();
    }catch(e){setError(explain(e));}finally{setBusy(false);}
  }
  if(!open)return <button className="quiet" onClick={()=>setOpen(true)}>{lesson?"编辑课时":"新增课时"}</button>;
  const key=lesson?.id??"new";
  return <form method="post" aria-label="编辑课时内容" onSubmit={save}>
    <label htmlFor={"title-"+key}>课时标题</label><input id={"title-"+key} name="title" maxLength={160} required value={title} onChange={e=>setTitle(e.target.value)}/>
    <label>课时格式<select value={kind} onChange={e=>{setKind(e.target.value as Format);setAsset(null);setFile(undefined);}}>{Object.entries(formatNames).map(([k,v])=><option key={k} value={k}>{v}</option>)}</select></label>
    <label>所属章节<select name="chapter" defaultValue={lesson?.chapter_id??""}><option value="">未分章</option>{chapters?.map(c=><option key={c.id} value={c.id}>{c.title}</option>)}</select></label>
    <label>课时排序号<input type="number" name="order" defaultValue={lesson?.sort_order??0}/></label>
    {textKind?<><label htmlFor={"md-"+key}>Markdown 正文</label><textarea id={"md-"+key} name="content_md" rows={10} required value={markdown} onChange={e=>setMarkdown(e.target.value)}/>{kind==="slide_md"&&<small>用单独一行的 --- 分页。</small>}
      <details><summary>正文预览</summary><Markdown skipHtml>{markdown}</Markdown></details></>:
      <label>课件文件（最大 30 MiB）<input key={kind} type="file" required={!asset} accept={extension} onChange={e=>setFile(e.target.files?.[0])}/>{lesson?.filename&&<small>{lesson.filename}</small>}</label>}
    <label><input type="checkbox" checked={preview} onChange={e=>setPreview(e.target.checked)}/> 允许未选课用户试看</label>
    <label><input type="checkbox" checked={published} onChange={e=>setPublished(e.target.checked)}/> 设为已发布课时</label>
    {error&&<p role="alert">{error}</p>}<div><button disabled={busy}>保存课时</button> <button className="quiet" type="button" disabled={busy} onClick={()=>setOpen(false)}>取消</button></div>
  </form>;
}

function CoursePage({ course, user, back }: {course:number;user:Account;back:()=>void}) {
  const [revision,setRevision]=useState(0), {data,error}=useLoad<Detail>("/courses/"+course,revision);
  const [grades,setGrades]=useState(false),[manage,setManage]=useState(false), [busy,setBusy]=useState(false), [problem,setProblem]=useState("");
  const archived=data?.status==="archived";
  const canEdit=!!data && !archived && (data.role==="teacher" || data.role==="ta" || user.global_role==="admin");
  async function action(name:string){setBusy(true);setProblem("");try{await api("/courses/"+course+"/"+name,"POST");setRevision(n=>n+1);}catch(e){setProblem(explain(e));}finally{setBusy(false);}}
  return <main><button className="quiet" onClick={back}>← 全部课程</button>{error && <p role="alert">{error}</p>}
    {data && <><h1>{data.title}</h1>{archived && <p>已归档</p>}
      {data.status==="draft" && (data.role==="teacher"||user.global_role==="admin") && <button disabled={busy} onClick={()=>action("publish")}>发布课程与习题</button>}
      {data.role==="guest" && user.id!==0 && data.status==="published" && !data.invite_required && <button disabled={busy} onClick={()=>action("join")}>加入课程</button>}
      {problem && <p role="alert">{problem}</p>}
      {(data.role!=="guest" || user.global_role==="admin") && <nav className="tabs"><button aria-pressed={!grades && !manage} onClick={()=>{setManage(false);setGrades(false);}}>课程内容</button><button aria-pressed={grades} onClick={()=>{setManage(false);setGrades(true);}}>成绩簿</button>{(data.role==="teacher"||user.global_role==="admin")&&<button aria-pressed={manage} onClick={()=>{setManage(true);setGrades(false);}}>成员与设置</button>}</nav>}
      {!grades && !manage && canEdit && <><Chapters course={data} refresh={()=>setRevision(n=>n+1)}/><LessonEditor course={course} chapters={data.chapters} done={()=>setRevision(n=>n+1)}/></>}
      {data.role==="guest" && user.id!==0 && data.invite_required&&<JoinCode joined={()=>setRevision(n=>n+1)}/>}
      {manage?<ManageCourse course={data} refresh={()=>setRevision(n=>n+1)} back={back}/>:grades?<Grades course={course}/>:data.lessons.slice().sort((a,b)=>{
        const pos=(ch?:number)=>data.chapters?.findIndex(x=>x.id===ch)??-1;
        return pos(a.chapter_id)-pos(b.chapter_id)||(a.sort_order??0)-(b.sort_order??0)||a.id-b.id;
      }).map(l=><div className="panel lesson" key={l.id}>
        <small>{data.chapters?.find(c=>c.id===l.chapter_id)?.title}</small><h2>{l.title}</h2>{canEdit && <LessonEditor key={l.revision} course={course} chapters={data.chapters} lesson={l} done={()=>setRevision(n=>n+1)}/>}
        {l.asset_id?<Suspense fallback={<p>加载阅读器…</p>}><FileReaderView key={l.asset_id} id={l.asset_id} kind={l.content_type??"docx"} name={l.filename??"课件"}/></Suspense>:l.content_type==="slide_md" && l.content_md?<Suspense fallback={<p>加载演示…</p>}><Slides text={l.content_md}/></Suspense>:l.content_md?<Markdown skipHtml>{l.content_md.replace(/^# [^\n]+\n/,"")}</Markdown>:<p>加入课程后可阅读。</p>}
        <Suspense fallback={null}>{canEdit && <ChoiceEditor course={course} lesson={l.id} onSave={()=>setRevision(n=>n+1)}/>}
          {data.choices?.filter(e=>e.lesson_id===l.id).map(e=><ChoiceProblem key={e.id+"-"+e.revision} item={e} course={course} edit={canEdit} answerable={data.status==="published"&&l.is_published&&e.is_published} refresh={()=>setRevision(n=>n+1)}/>)}</Suspense>
        {data.exercises.filter(e=>e.lesson_id===l.id).map(e=><Submission key={e.id} exercise={e} archived={archived} canEdit={canEdit}/>)}</div>)}</>}
  </main>;
}

function Courses({select,guest=false}:{select:(id:number)=>void;guest?:boolean}){
  const {data,error}=useLoad<Course[]>("/courses");
  return <main><h1>课程</h1>{!guest&&<JoinCode joined={select}/>} {error&&<p role="alert">{error}</p>}{!data&&!error&&<p>正在读取课程…</p>}
    <div className="catalog">{data?.map(c=><button className="card" key={c.id} onClick={()=>select(c.id)}><small>{c.status==="archived"?"已归档":c.status==="draft"?"待发布":c.role==="guest"?"开放选课":"我的课程"}</small><strong>{c.title}</strong><span>进入课程 →</span></button>)}</div>
    {data?.length===0&&<p>暂无已发布课程。</p>}</main>;
}
export function Classroom(){
  const [guest,setGuest]=useState(false),[admin,setAdmin]=useState(false), [notice,setNotice]=useState("");
  const [user,setUser]=useState<Account>(),[boot,setBoot]=useState(true),[error,setError]=useState(""),[course,setCourse]=useState<number>();
  useEffect(()=>{const c=new AbortController();api<Account>("/me","GET",undefined,c.signal).then(u=>{if(!c.signal.aborted)setUser(u);}).catch(e=>{if(!c.signal.aborted && !(e instanceof ApiError&&e.status===401))setError(explain(e));}).finally(()=>{if(!c.signal.aborted)setBoot(false);});return()=>c.abort();},[]);
  return <div className="classroom"><header><a href="/">EduOJ</a><nav><a href="/status">集群状态</a>{!user&&<button className="quiet" onClick={()=>{setCourse(undefined);setGuest(v=>!v);}}>{guest?"返回登录":"浏览公开课程"}</button>}{user && <>{user.global_role==="admin" && <button className="quiet" onClick={()=>setAdmin(v=>!v)}>{admin?"课程首页":"管理员后台"}</button>}<span>{user.display_name}</span><button className="quiet" onClick={async()=>{try{await logout();setAdmin(false);setUser(undefined);setCourse(undefined);setError("");}catch(e){setError(explain(e));}}}>退出</button></>}</nav></header>
    {notice && <p role="status">{notice}</p>}{error&&<p role="alert">{error}</p>}{boot?<main>正在读取会话…</main>:!user&&guest?(course?<CoursePage course={course} user={{id:0,username:"",display_name:"",global_role:"guest"}} back={()=>setCourse(undefined)}/>:<Courses select={setCourse} guest/>):!user?<Login success={u=>{setError("");setNotice("");setUser(u);}}/>:admin && user.global_role==="admin"?<AdminPanel signedOut={()=>{forgetSession();setUser(undefined);setCourse(undefined);setAdmin(false);setNotice("密码已更新，请用新密码重新登录。");}}/>:course?<CoursePage course={course} user={user} back={()=>setCourse(undefined)}/>:<Courses select={setCourse}/>}</div>;
}
