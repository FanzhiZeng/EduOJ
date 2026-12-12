import { lazy, Suspense, useEffect, useState, type FormEvent } from "react";
import { Grades } from "./Grades";
import { MySubmissions } from "./MySubmissions";
import { Review } from "./Review";
import { watchSubmission } from "./watchSubmission";
import { Testcases } from "./Testcases";
import { AdminPanel } from "./AdminPanel";
import Markdown from "react-markdown";
import { Account, api, ApiError, Course, Detail, explain, forgetSession, login, logout, register, Verdict } from "./api";
import { binary } from "./api";
import { ManageCourse, JoinCode, Chapters } from "./Management";
import type { Format } from "./Courseware";
const Programming=lazy(()=>import("./Programming").then(m=>({default:m.Programming})));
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

function Submission({ exercise, archived, canEdit, user, refresh,courseRevision,preview }: {preview:boolean;courseRevision?:number;exercise:Detail["exercises"][number];archived:boolean;canEdit:boolean;user:number;refresh:()=>void}) {
  const [sid,setSid]=useState<number>(), [result,setResult]=useState<Verdict>();
  const [error,setError]=useState(""), [retry,setRetry]=useState(0);
  useEffect(()=>{
    if (!sid) return;
    return watchSubmission(sid,setResult,e=>setError(explain(e)));
  },[sid,retry]);

  const [changing,setChanging]=useState(false);
  async function visibility(){
    setChanging(true);setError("");
    try{
      await api("/exercises/"+exercise.id+"/visibility","PATCH",{is_visible:!exercise.is_visible,course_revision:courseRevision});
      refresh();
    }catch(e){setError(explain(e))}finally{setChanging(false)}
  }
  return <article className="problem"><h3>{exercise.title}</h3>{canEdit&&<div className="reader-tools"><button type="button" className="quiet" disabled={changing} onClick={visibility}>
      {exercise.is_visible?"隐藏编程题":"显示编程题"}</button>
      <small>{!exercise.is_visible?"本题已隐藏":!exercise.effective_visible?"上级已隐藏":"本题可见"} · 教职试答不计入成绩</small>
    </div>}
    <Markdown skipHtml>{exercise.prompt_md}</Markdown>
    <p className="meta">{exercise.purpose==="graded"?"计分作业":"练习"} · {exercise.max_score} 分 · {exercise.time_limit_ms} ms · {exercise.memory_limit_mb} MiB</p>
    {exercise.samples.map((s,i)=><div className="samples" key={i}><div><strong>样例输入</strong><pre>{s.input}</pre></div><div><strong>样例输出</strong><pre>{s.output}</pre></div></div>)}
    {!preview&&<>
    <Testcases exercise={exercise.id} edit={canEdit}/>
    <Suspense fallback={<p>正在加载代码编辑器…</p>}><Programming exercise={exercise} archived={archived} canEdit={canEdit} user={user} refresh={refresh} onSent={id=>{setResult(undefined);setError("");setSid(id)}}/></Suspense>
    </>}
    {error && <p role="alert">{error} {sid && <button className="quiet" onClick={()=>{setError("");setRetry(n=>n+1);}}>刷新结果</button>}</p>}
    {sid && <div aria-live="polite" className="verdict"><strong>提交 #{sid}</strong> · {result?.status??"Pending"}{result?.score!=null && " · "+result.score+" 分"}
      {result?.compile_output && <pre>{result.compile_output}</pre>}
      {result?.cases.map(c=><p key={c.case_no}>测试点 {c.case_no}　{c.status}　{c.time_ms} ms　{c.memory_kb} KiB{c.note && <small>　教学备注：{c.note}</small>}</p>)}</div>}
  </article>;
}

function LessonEditor({course,courseRevision,lesson,chapters,done}:{course:number;courseRevision?:number;chapters?:Detail["chapters"];lesson?:Detail["lessons"][number];done:()=>void}){
  const [open,setOpen]=useState(false),[error,setError]=useState(""),[busy,setBusy]=useState(false);
  const [title,setTitle]=useState(lesson?.title??""),[markdown,setMarkdown]=useState(lesson?.content_md??"");
  const [visible,setVisible]=useState(lesson?.is_visible??false);
  const [material,setMaterial]=useState(lesson?.asset_visible??false);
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
      await api(path,lesson?"PUT":"POST",{title,content_md:textKind?markdown:"",is_visible:visible,asset_visible:material,course_revision:courseRevision,revision:lesson?.revision??0,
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
    <label><input type="checkbox" checked={visible} onChange={e=>setVisible(e.target.checked)}/> 课时可见</label>
    <label><input type="checkbox" checked={material} onChange={e=>setMaterial(e.target.checked)}/> 课件可见</label>
    <small>隐藏课件保留本课时的习题。隐藏课时会同时隐藏其下的课件和习题。</small>
    {error&&<p role="alert">{error} <button type="button" className="quiet" onClick={()=>{setOpen(false);setError("");done()}}>刷新课程</button></p>}<div><button disabled={busy}>保存课时</button> <button className="quiet" type="button" disabled={busy} onClick={()=>setOpen(false)}>取消</button></div>
  </form>;
}

function lessonStatus(data:Detail,lesson:Detail["lessons"][number]){
  const chapter=data.chapters?.find(ch=>ch.id===lesson.chapter_id);
  const hidden=chapter?.is_visible===false?"章节「"+chapter.title+"」已隐藏":!lesson.is_visible?"课时已隐藏":"";
  if(hidden)return hidden+"，下属课件与习题均不可见，计分作业暂不计分。";
  const material=lesson.asset_visible===false?"课件已隐藏，习题单独设置":"课件可见";
  const preview=data.visibility==="public"&&data.learning_open&&!data.archived_at&&data.status!=="archived"&&lesson.asset_visible&&(chapter?.is_free_preview||lesson.is_free_preview);
  return "课时可见 · "+material+(preview?" · 游客可试看":"");
}

function CoursePage({ course, user, back }: {course:number;user:Account;back:()=>void}) {
  const [preview,setPreview]=useState(false);
  const [revision,setRevision]=useState(0);
  const {data,error}=useLoad<Detail>("/courses/"+course+(preview?"?view=student":""),revision);
  const [tab,setTab]=useState<"lessons"|"grades"|"review"|"manage"|"history">("lessons");
  const [busy,setBusy]=useState(false), [problem,setProblem]=useState("");
  const archived=Boolean(data?.archived_at)||data?.status==="archived";
  const manageMembers=!preview&&(data?.role==="teacher" || user.global_role==="admin");
  const staff=!preview&&(manageMembers || data?.role==="ta");
  const canEdit=!!data && !archived && staff;
  const settings=staff;
  const learning=data?.learning_open??data?.status==="published";
  async function access(){
    if(!data||busy)return;
    if(learning&&!window.confirm("关闭后学生将暂停学习和提交，历史成绩保留。确认关闭？"))return;
    setBusy(true);setProblem("");
    try{
      await api("/courses/"+course+"/learning-access","PATCH",{learning_open:!learning,revision:data.revision});
      setRevision(n=>n+1);
    }catch(e){setProblem(explain(e))}finally{setBusy(false)}
  }
  async function action(name:string){setBusy(true);setProblem("");try{await api("/courses/"+course+"/"+name,"POST");setRevision(n=>n+1);}catch(e){setProblem(explain(e));}finally{setBusy(false);}}
  return <main><button className="quiet" onClick={back}>← 全部课程</button>{error && <p role="alert">{error} <button className="quiet" onClick={()=>setRevision(n=>n+1)}>重试</button></p>}
    {!data&&!error&&<p role="status">正在读取课程…</p>}
    {preview&&<div className="preview-bar"><strong>学生视图 · 只读</strong>
      <button onClick={()=>setPreview(false)}>返回教学工作台</button>
      <p>按在籍学生的权限显示课件和题目。预览中不加载个人记录、测试点或提交工具。</p>
    </div>}
    {data && <><h1>{data.title}</h1>
      {staff&&<p className="course-context">{user.global_role==="admin"?"平台管理员":manageMembers?"本课教师":"本课助教"} · {data.visibility==="public"?"公开课":"私有课"} · {archived?"停止招生":data.enrollment_mode==="self"?"自助选课":data.enrollment_mode==="invite"?"凭码加入":"手动添加学生"}</p>}
      {data.description&&<p>{data.description}</p>}
      <div className="access-bar">
        <div>
          <strong>{archived?"已归档":learning?"学习入口已开放":"尚未开课"}</strong>
          <p>{archived?(learning?"仅供复习和查分，已停止招生与提交。":"归档前学习入口未开放，仍可查看历史和成绩。"):staff?
            (learning?"学生只能看到设为可见的内容。":"开放入口不会自动显示隐藏内容。"):
            data.role==="student"?(learning?"按课程进度学习和提交作业。":"学习入口暂未开放，已有成绩仍可查询。"):
            user.id===0?"请先登录后加入课程。":data.enrollment_mode==="manual"?"请联系教学团队添加学生。":data.enrollment_mode==="invite"?"凭课程邀请码加入。":"加入后可在开课时学习。"}</p>
        </div>
        {staff&&<div className="course-actions">
          {tab==="lessons"&&<button className="quiet" disabled={busy} onClick={()=>{setProblem("");setPreview(true)}}>查看学生视图</button>}
          {!archived&&manageMembers&&<button disabled={busy} onClick={access}>{learning?"关闭学习入口":"开始授课"}</button>}
        </div>}
        {!staff&&!archived&&data.role==="guest"&&user.id!==0&&data.enrollment_mode==="self"&&<button disabled={busy} onClick={()=>action("join")}>加入课程</button>}
      </div>
      {problem && <p role="alert">{problem} <button className="quiet" onClick={()=>{setProblem("");setRevision(n=>n+1)}}>刷新课程</button></p>}
      {!preview&&(data.role!=="guest" || user.global_role==="admin") && <nav aria-label="课程功能" className="tabs">
        <button aria-pressed={tab==="lessons"} onClick={()=>setTab("lessons")}>课程内容</button>
        <button aria-pressed={tab==="history"} onClick={()=>setTab("history")}>我的提交</button>
        <button aria-pressed={tab==="grades"} onClick={()=>setTab("grades")}>成绩簿</button>
        {staff&&<button aria-pressed={tab==="review"} onClick={()=>setTab("review")}>提交审阅</button>}
        {settings&&<button aria-pressed={tab==="manage"} onClick={()=>setTab("manage")}>选课与成员</button>}
      </nav>}
      {tab==="lessons"&&data.lessons.length===0&&(staff||learning)&&<p className="course-empty">{canEdit?"还没有课时，可先编排章节或直接新增课时。":"暂无可查看的课时。"}</p>}
      {tab==="lessons" && canEdit && <><Chapters course={data} refresh={()=>setRevision(n=>n+1)}/><LessonEditor courseRevision={data.revision} course={course} chapters={data.chapters} done={()=>setRevision(n=>n+1)}/></>}
      {!staff&&!archived&&data.role==="guest" && user.id!==0 && data.enrollment_mode==="invite"&&<JoinCode joined={()=>setRevision(n=>n+1)}/>}
      {tab==="history"?<MySubmissions key={course} course={course}/>:tab==="review"&&staff?<Review course={data}/>:tab==="manage"&&settings?<ManageCourse manageMembers={manageMembers} course={data} refresh={()=>setRevision(n=>n+1)} back={back}/>:tab==="grades"?<Grades course={course} staff={staff} plan={canEdit?{detail:data,teacher:manageMembers,refresh:()=>setRevision(n=>n+1)}:undefined}/>:data.lessons.slice().sort((a,b)=>{
        const pos=(ch?:number)=>data.chapters?.findIndex(x=>x.id===ch)??-1;
        return pos(a.chapter_id)-pos(b.chapter_id)||(a.sort_order??0)-(b.sort_order??0)||a.id-b.id;
      }).map(l=><div className="panel lesson" key={l.id}>
        <small>{data.chapters?.find(c=>c.id===l.chapter_id)?.title}</small><h2>{l.title}</h2>
        {staff&&<p className="meta">{lessonStatus(data,l)}</p>}
        {canEdit && <LessonEditor courseRevision={data.revision} key={l.revision} course={course} chapters={data.chapters} lesson={l} done={()=>setRevision(n=>n+1)}/>}
        {l.asset_id?<Suspense fallback={<p>加载阅读器…</p>}><FileReaderView lesson={l.id} key={l.asset_id} id={l.asset_id} kind={l.content_type??"docx"} name={l.filename??"课件"}/></Suspense>:l.content_type==="slide_md" && l.content_md?<Suspense fallback={<p>加载演示…</p>}><Slides text={l.content_md}/></Suspense>:l.content_md?<Markdown skipHtml>{l.content_md.replace(/^# [^\n]+\n/,"")}</Markdown>:<p>{l.asset_visible===false?"本课件暂未开放。":"加入课程后可阅读。"}</p>}
        <Suspense fallback={null}>{canEdit && <ChoiceEditor courseRevision={data.revision} course={course} lesson={l.id} onSave={()=>setRevision(n=>n+1)}/>}
          {data.choices?.filter(e=>e.lesson_id===l.id).map(e=><ChoiceProblem key={e.id+"-"+e.revision} item={e} courseRevision={data.revision} course={course} edit={canEdit} preview={preview} answerable={!preview&&!archived&&(staff||(learning&&l.is_visible&&e.is_visible))} refresh={()=>setRevision(n=>n+1)}/>)}</Suspense>
        {data.exercises.filter(e=>e.lesson_id===l.id).map(e=><Submission preview={preview} courseRevision={data.revision} key={e.id} exercise={e} archived={archived} canEdit={canEdit} user={user.id} refresh={()=>setRevision(n=>n+1)}/>)}</div>)}</>}
  </main>;
}

function Courses({select,guest=false}:{select:(id:number)=>void;guest?:boolean}){
  const {data,error}=useLoad<Course[]>("/courses");
  return <main><h1>课程</h1>{!guest&&<JoinCode joined={select}/>} {error&&<p role="alert">{error}</p>}{!data&&!error&&<p>正在读取课程…</p>}
    <div className="catalog">{data?.map(c=><button className="card" key={c.id} onClick={()=>select(c.id)}><small>{c.archived_at||c.status==="archived"?"已归档":!(c.learning_open??c.status==="published")?"尚未开课":c.role==="guest"?(c.enrollment_mode==="self"?"开放选课":c.enrollment_mode==="invite"?"凭码加入":"联系教师"):"我的课程"}</small><strong>{c.title}</strong><span>进入课程 →</span></button>)}</div>
    {data?.length===0&&<p>暂无可查看的课程。</p>}</main>;
}
export function Classroom(){
  const [guest,setGuest]=useState(false),[admin,setAdmin]=useState(false), [notice,setNotice]=useState("");
  const [user,setUser]=useState<Account>(),[boot,setBoot]=useState(true),[error,setError]=useState(""),[course,setCourse]=useState<number>();
  useEffect(()=>{const c=new AbortController();api<Account>("/me","GET",undefined,c.signal).then(u=>{if(!c.signal.aborted)setUser(u);}).catch(e=>{if(!c.signal.aborted && !(e instanceof ApiError&&e.status===401))setError(explain(e));}).finally(()=>{if(!c.signal.aborted)setBoot(false);});return()=>c.abort();},[]);
  return <div className="classroom"><header><a href="/">EduOJ</a><nav><a href="/status">集群状态</a>{!user&&<button className="quiet" onClick={()=>{setCourse(undefined);setGuest(v=>!v);}}>{guest?"返回登录":"浏览公开课程"}</button>}{user && <>{user.global_role==="admin" && <button className="quiet" onClick={()=>setAdmin(v=>!v)}>{admin?"课程首页":"管理员后台"}</button>}<span>{user.display_name}</span><button className="quiet" onClick={async()=>{try{await logout();setAdmin(false);setUser(undefined);setCourse(undefined);setError("");}catch(e){setError(explain(e));}}}>退出</button></>}</nav></header>
    {notice && <p role="status">{notice}</p>}{error&&<p role="alert">{error}</p>}{boot?<main>正在读取会话…</main>:!user&&guest?(course?<CoursePage course={course} user={{id:0,username:"",display_name:"",global_role:"guest"}} back={()=>setCourse(undefined)}/>:<Courses select={setCourse} guest/>):!user?<Login success={u=>{setError("");setNotice("");setUser(u);}}/>:admin && user.global_role==="admin"?<AdminPanel signedOut={()=>{forgetSession();setUser(undefined);setCourse(undefined);setAdmin(false);setNotice("密码已更新，请用新密码重新登录。");}}/>:course?<CoursePage course={course} user={user} back={()=>setCourse(undefined)}/>:<Courses select={setCourse}/>}</div>;
}
