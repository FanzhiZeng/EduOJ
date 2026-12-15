import { useLoad } from "./useLoad";
import { lazy, Suspense, useEffect, useLayoutEffect, useRef, useState, type FormEvent } from "react";
import { Grades } from "./Grades";
import { MySubmissions } from "./MySubmissions";
import { Review } from "./Review";
import { watchSubmission } from "./watchSubmission";
import { Testcases } from "./Testcases";
import { StatusPage } from "../pages/StatusPage";
import { AdminPanel, Profile, PasswordForm } from "./AdminPanel";
import Markdown from "react-markdown";
import { Account, api, ApiError, Course, Detail, explain, forgetSession, login, logout, register, Verdict } from "./api";
import { binary } from "./api";
import { ManageCourse, JoinCode, Chapters } from "./Management";
import type { Format } from "./Courseware";
const Programming=lazy(()=>import("./Programming").then(m=>({default:m.Programming})));
const Bank=lazy(()=>import("./Bank").then(m=>({default:m.Bank})));
const BankPicker=lazy(()=>import("./Bank").then(m=>({default:m.BankPicker})));
const ReferenceActions=lazy(()=>import("./Bank").then(m=>({default:m.ReferenceActions})));
const Statement=lazy(()=>import("./Statement").then(m=>({default:m.Statement})));
const ChoiceProblem=lazy(()=>import("./Choices").then(m=>({default:m.ChoiceProblem})));
const FileReaderView=lazy(()=>import("./Courseware").then(m=>({default:m.FileLesson})));
const Slides=lazy(()=>import("./Slides"));
const formatNames:Record<Format,string>={markdown:"Markdown",slide_md:"Markdown 幻灯片",docx:"Word 文档",slide_pdf:"PDF 幻灯片",slide_pptx:"PowerPoint 幻灯片"};
import "./classroom.css";
import { Catalog, SiteHeader } from "./Catalog";
import "./catalog.css";
import { createPortal } from "react-dom";
import { canLeaveEditor, CourseOutline, LessonSteps, orderedLessons, type View } from "./CourseOutline";
import type { Language } from "./api";
import "./workspace.css";
import "./teaching.css";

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
  return <main className="entry"><h1>{signup?"创建学习账号":"登录 EduOJ"}</h1>
    <form key={String(signup)} method="post" onSubmit={submit}>
      <label htmlFor="username">{signup?"用户名":"用户名或邮箱"}</label>
      <input id="username" autoCorrect="off" name="username" autoComplete="username" autoCapitalize="none" spellCheck={false} required
        pattern={signup?"[a-z0-9_][a-z0-9_\\-]{2,31}":undefined} />
      {signup && <><small>3–32 位小写字母、数字、下划线或连字符</small><label htmlFor="email">邮箱</label><input required type="email" id="email" name="email" autoComplete="email" /></>}
      <label htmlFor="password">密码</label><input required minLength={signup?8:undefined} id="password" name="password" type="password" autoComplete={signup?"new-password":"current-password"} />
      {signup && <small>8–72 字节</small>}
      {error && <p role="alert">{error}</p>}
      <button disabled={busy}>{busy?"正在处理…":signup?"注册并登录":"登录"}</button>
    </form><button className="quiet" disabled={busy} onClick={()=>{setSignup(!signup);setError("");}}>{signup?"返回登录":"创建账号"}</button></main>;
}

function Submission({ course,exercise, archived, canEdit, user, refresh,courseRevision,preview, sid, setSid, language, onLanguage }: {
  course:number;sid?:number; setSid:(id:number)=>void; language?:Language; onLanguage:(value:Language)=>void;
  preview:boolean;courseRevision?:number;exercise:Detail["exercises"][number];archived:boolean;canEdit:boolean;user:number;refresh:()=>void}) {
  const [result,setResult]=useState<Verdict>();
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
    {canEdit&&exercise.source_id&&<Suspense fallback={null}><ReferenceActions item={exercise} where={{course,lesson:exercise.lesson_id,courseRevision:courseRevision!}} refresh={refresh}/></Suspense>}
    <p className="meta">{exercise.purpose==="graded"?"计分作业":"练习"}{exercise.max_score!=null && " · "+exercise.max_score+" 分"} · {exercise.time_limit_ms} ms · {exercise.memory_limit_mb} MiB</p>
    <Suspense fallback={<p>读取题面…</p>}><Statement text={exercise.prompt_md} samples={exercise.samples}/></Suspense>
    {!preview&&<>
    <Testcases exercise={exercise.id} edit={canEdit} linked={!!exercise.source_id}/>
    <Suspense fallback={<p>正在加载代码编辑器…</p>}><Programming language={language} onLanguage={onLanguage} exercise={exercise} archived={archived} canEdit={canEdit} user={user} refresh={refresh} onSent={id=>{setResult(undefined);setError("");setSid(id)}}/></Suspense>
    </>}
    {error && <p role="alert">{error} {sid && <button className="quiet" onClick={()=>{setError("");setRetry(n=>n+1);}}>刷新结果</button>}</p>}
    {sid && <div aria-live="polite" className="verdict"><strong>提交 #{sid}</strong> · {result?.status??"正在读取结果…"}{result?.score!=null && " · "+result.score+" 分"}
      {result?.compile_output && <pre>{result.compile_output}</pre>}
      {result?.cases.map(c=><p key={c.case_no}>测试点 {c.case_no}　{c.status}　{c.time_ms} ms　{c.memory_kb} KiB{c.note && <small>　教学备注：{c.note}</small>}</p>)}</div>}
  </article>;
}

type Lesson=Detail["lessons"][number];
type PreviewTarget={id:number; draft?:Lesson; file?:File};

function LessonMaterial({lesson:l, file, inspect=false}:{lesson:Lesson;file?:File;inspect?:boolean}){
  if(l.asset_id||file) return <Suspense fallback={<p>加载阅读器…</p>}>
    <FileReaderView key={l.id+":"+l.asset_id} id={l.asset_id??0} lesson={l.id} kind={l.content_type??"docx"}
      name={file?.name??l.filename??"课件"} localFile={file} autoPreview={inspect}/>
  </Suspense>;
  if(l.content_type==="slide_md" && l.content_md)return <Suspense fallback={<p>加载演示…</p>}><Slides key={l.id} text={l.content_md}/></Suspense>;
  if(l.content_md)return <Markdown skipHtml>{l.content_md.replace(/^# [^\n]+\n/,"")}</Markdown>;
  return <p>{inspect?"还没有课件内容。":l.asset_visible===false?"本课件暂未开放。":"加入课程后可阅读。"}</p>;
}

// Keep the editor mounted under a modal. Paging a draft must never change the
// course selection, persist the draft or send it through the student endpoint.
function LessonPreview({data,target,close}:{data:Detail;target:PreviewTarget;close:()=>void}){
  const dialog=useRef<HTMLDialogElement>(null);
  const [id,setId]=useState(target.id);
  const lessons=orderedLessons(target.draft?{...data,lessons:[
    ...data.lessons.filter(item=>item.id!==target.id),target.draft
  ]}:data);
  const l=lessons.find(item=>item.id===id);
  useLayoutEffect(()=>{
    const el=dialog.current!;
    el.showModal();
    return ()=>el.close();
  },[]);
  useLayoutEffect(()=>{if(dialog.current)dialog.current.scrollTop=0},[id]);
  return <dialog ref={dialog} className="lesson-preview" aria-label="教师课时预览"
    onCancel={e=>{e.preventDefault();close()}}>
    <div className="preview-head">
      <div className="preview-actions"><strong>教师预览 · 只读</strong>
        <button type="button" onClick={close}>{target.draft?"返回编辑":"返回课程"}</button>
      </div>
      {l&&<LessonSteps lessons={lessons} index={lessons.indexOf(l)} onNavigate={setId}/>}
    </div>
    {l?<article className="lesson" key={l.id}>
      <small>含隐藏内容，学生可见范围以「查看学生视图」为准。</small>
      <h2 className="lesson-heading" aria-live="polite">{l.title||"未命名课时"}</h2>
      <LessonMaterial lesson={l} file={l.id===target.id?target.file:undefined} inspect/>
      {data.choices?.filter(q=>q.lesson_id===id).map(q=>
        <Suspense key={q.id} fallback={<p>加载习题…</p>}>
          <ChoiceProblem item={q} draft={[]} onSelect={()=>{}} course={data.id} edit={false}
            preview answerable={false} refresh={()=>{}}/>
        </Suspense>)}
      {data.exercises.filter(q=>q.lesson_id===id).map(q=>
        <article className="problem" key={q.id}><h3>{q.title}</h3>
          <Suspense fallback={<p>读取题面…</p>}><Statement text={q.prompt_md} samples={q.samples}/></Suspense>
        </article>)}
    </article>:<p role="status">此课时已不可用，请返回课程。</p>}
  </dialog>
}

type LessonEditorProps = {
  inspect:(target:PreviewTarget)=>void;
  course:number;
  courseRevision?:number;
  chapters?:Detail["chapters"];
  lesson?:Detail["lessons"][number];
  done:(saved?:number)=>void;
};

function LessonEditor(props:LessonEditorProps){
  const [open,setOpen]=useState(false);
  if(!open)return <button className="quiet" onClick={()=>setOpen(true)}>{props.lesson?"编辑课时":"新增课时"}</button>;
  return <LessonForm {...props} close={()=>setOpen(false)}/>;
}

function LessonForm({course,courseRevision,lesson,chapters,done,close,inspect}:LessonEditorProps & {close:()=>void}){
  const [error,setError]=useState(""),[busy,setBusy]=useState(false);
  const [title,setTitle]=useState(lesson?.title??""),[markdown,setMarkdown]=useState(lesson?.content_md??"");
  const [visible,setVisible]=useState(lesson?.is_visible??false);
  const [material,setMaterial]=useState(lesson?.asset_visible??false);
  const [kind,setKind]=useState<Format>(lesson?.content_type??"markdown"),[asset,setAsset]=useState(lesson?.asset_id??null);
  const [file,setFile]=useState<File>(),[preview,setPreview]=useState(lesson?.is_free_preview??false);
  const extension=kind==="docx"?".docx":kind==="slide_pdf"?".pdf":".pptx";
  const textKind=kind==="markdown"||kind==="slide_md";
  async function save(event:FormEvent){
    event.preventDefault();setBusy(true);setError("");
    const openAfterSave=(event.nativeEvent as SubmitEvent).submitter?.getAttribute("value")==="preview";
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
      const saved=await api<{id:number}>(path,lesson?"PUT":"POST",{title,content_md:textKind?markdown:"",is_visible:visible,asset_visible:material,course_revision:courseRevision,revision:lesson?.revision??0,
        content_type:kind,asset_id:assetId,is_free_preview:preview,chapter_id:Number(fields.get("chapter"))||null,sort_order:Number(fields.get("order"))});
      close();done(saved?.id);
      if(openAfterSave&&saved?.id)inspect({id:saved.id});
    }catch(e){setError(explain(e));}finally{setBusy(false);}
  }
  function previewDraft(form:HTMLFormElement){
    if(file&&(!file.name.toLowerCase().endsWith(extension)||file.size>30*1024*1024)){
      setError("请选择 30 MiB 以内的 "+extension+" 文件");return;
    }
    const fields=new FormData(form);
    const id=lesson?.id??Number.MAX_SAFE_INTEGER;
    inspect({id,file,draft:{id,title,content_type:kind,content_md:textKind?markdown:null,
      revision:lesson?.revision??0,is_visible:visible,asset_visible:material,asset_id:asset??undefined,
      filename:file?.name??lesson?.filename,chapter_id:Number(fields.get("chapter"))||undefined,
      sort_order:Number(fields.get("order"))}});
  }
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
    {error&&<p role="alert">{error} <button type="button" className="quiet" onClick={()=>{close();done()}}>刷新课程</button></p>}<div className="lesson-form-actions">
      <button disabled={busy}>保存课时</button>
      <button disabled={busy} value="preview">保存并预览</button>
      <button className="quiet" type="button" disabled={busy} onClick={e=>previewDraft(e.currentTarget.form!)}>预览课时</button>
      <button className="quiet" type="button" disabled={busy} onClick={close}>取消</button>
    </div>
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

function CoursePage({ course, user, back, slot, fromAdmin=false }: {
  fromAdmin?:boolean;
  course:number; user:Account; back:()=>void; slot:HTMLDivElement|null;
}) {
  const [preview,setPreview]=useState(false);
  const [revision,setRevision]=useState(0);
  const {data,error}=useLoad<Detail>("/courses/"+course+(preview?"?view=student":""),revision);
  const [tab,setTab]=useState<View>("lessons");
  // A successful PATCH reloads the authorized course and remounts ManageCourse.
  const [managementNotice,setManagementNotice]=useState("");
  function refreshManagement(notice="") {
    setManagementNotice(notice);
    setRevision(n=>n+1);
  }
  const positionKey = "eduoj:lesson:"+user.id+":"+course;
  const [selected,setSelected] = useState<number|undefined>(()=>{
    try { return Number(sessionStorage.getItem(positionKey)) || undefined; }
    catch { return undefined; }
  });
  const [inspection,inspect]=useState<PreviewTarget>();
  const [previewLesson,setPreviewLesson] = useState<number>();
  const [answers,setAnswers] = useState<Record<string,number[]>>({});
  const [runs,setRuns] = useState<Record<number,number>>({});
  const [languages,setLanguages] = useState<Record<number,Language>>({});
  const lessons = data ? orderedLessons(data) : [];
  const requested = preview ? previewLesson ?? selected : selected;
  const current = lessons.find(l=>l.id===requested) ?? lessons[0];
  const content = useRef<HTMLDivElement>(null);
  const [focusRequest, moveFocus]=useState(0);

  function choose(view:View,id?:number) {
    setManagementNotice("");
    setTab(view);
    if (id!==undefined) (preview ? setPreviewLesson : setSelected)(id);
    moveFocus(n=>n+1);
  }
  function saved(id?:number) {
    if (id) choose("lessons",id);
    setRevision(n=>n+1);
  }
  useLayoutEffect(()=>{
    if (!data || !focusRequest) return;
    const target = content.current?.querySelector<HTMLElement>(".lesson-heading") ?? content.current;
    target?.focus({preventScroll:true});
    target?.scrollIntoView?.({block:"start"});
  },[data,focusRequest]);

  useEffect(()=>{
    if (!data) return;
    // A click can select a new lesson before this render's effect runs.
    if (preview) {
      setPreviewLesson(prev=>prev===previewLesson ? current?.id : prev);
      return;
    }
    setSelected(prev=>prev===selected ? current?.id : prev);
    try {
      if (current) sessionStorage.setItem(positionKey,String(current.id));
      else sessionStorage.removeItem(positionKey);
    } catch { /* navigation still works when storage is blocked */ }
  },[data,current?.id,positionKey,preview,selected,previewLesson]);

  // Keep only drafts for exercises in the current authorized projection.
  useEffect(()=>{
    if (preview || !data) return;
    const choices=new Set(data.choices?.map(e=>e.id+":"+e.revision));
    const programs=new Set(data.exercises.map(e=>e.id));
    setAnswers(old=>Object.fromEntries(Object.entries(old).filter(([k])=>choices.has(k))));
    setRuns(old=>Object.fromEntries(Object.entries(old).filter(([k])=>programs.has(Number(k)))));
    setLanguages(old=>Object.fromEntries(Object.entries(old).filter(([k])=>programs.has(Number(k)))));
  },[data,preview]);
  useEffect(()=>{
    function warn(event:BeforeUnloadEvent) {
      if(document.querySelector(".workspace form[data-edited]")) event.preventDefault();
    }
    window.addEventListener("beforeunload",warn);
    return ()=>window.removeEventListener("beforeunload",warn);
  },[]);
  const [busy,setBusy]=useState(false), [problem,setProblem]=useState("");
  const archived=Boolean(data?.archived_at)||data?.status==="archived";
  const manageMembers=!preview&&(data?.role==="teacher" || user.global_role==="admin");
  const staff=!preview&&(manageMembers || data?.role==="ta");
  const canEdit=!!data && !archived && staff;
  const l = tab==="lessons" ? current : undefined;
  const learning=data?.learning_open??data?.status==="published";
  const showAccess = archived || !learning || (!staff && data?.role==="guest");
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
  const heading = <>
    <button className="quiet course-back" aria-label={fromAdmin?"← 课程管理":"← 全部课程"} title={fromAdmin?"返回课程管理":"返回课程首页"}
      onClick={()=>{if(canLeaveEditor()) back()}}>←</button>
    <h1 title={data?.title}>{data?.title ?? "课程"}</h1>
  </>;
  return <main className="workspace" onChangeCapture={event=>{
    if(!staff) return;
    const form=(event.target as HTMLElement).closest("form:not(.choice-answer,.code-answer,.review-filter)");
    if(form) form.setAttribute("data-edited","true");
  }} onResetCapture={event=>{
    if (event.target instanceof HTMLFormElement) delete event.target.dataset.edited;
  }}>
    {slot && createPortal(heading,slot)}
    {error && <p role="alert">{error} <button className="quiet" onClick={()=>setRevision(n=>n+1)}>重试</button></p>}
    {!data&&!error&&<p role="status">正在读取课程…</p>}
    {staff&&data&&inspection&&<LessonPreview target={inspection} data={data} close={()=>inspect(undefined)}/>}
    {preview&&<div className="preview-bar"><strong>学生视图 · 只读</strong>
      <button onClick={()=>setPreview(false)}>返回教学工作台</button>
      <p>按在籍学生的权限显示课件和题目。预览中不加载个人记录、测试点或提交工具。</p>
    </div>}
    {data && <div className="learning-layout">
      <CourseOutline data={data} lessons={lessons} current={current} view={tab}
        preview={preview} staff={staff} choose={choose}/>
      <div className="learning-content" tabIndex={-1} ref={content}>
      {staff && tab==="lessons" && <div className="teaching-tools">
        {user.global_role==="admin" && data.role==="guest" && !archived && data.visibility==="public" && data.enrollment_mode==="self" &&
          <button className="quiet" disabled={busy} onClick={()=>{if(canLeaveEditor()) void action("join")}}>加入课程</button>}
        {tab==="lessons" && <button className="quiet" disabled={busy}
          onClick={()=>{if(canLeaveEditor()){setProblem("");setPreviewLesson(undefined);setPreview(true)}}}>查看学生视图</button>}
        {!archived && manageMembers && <button className="quiet" disabled={busy}
          onClick={()=>{if(canLeaveEditor()) void access()}}>{learning?"关闭学习入口":"开始授课"}</button>}
      </div>}
      {staff&&tab==="lessons"&&<p className="course-context">{user.global_role==="admin"?"平台管理员":manageMembers?"本课教师":"本课助教"} · {data.visibility==="public"?"公开课":"私有课"} · {archived?"停止招生":data.enrollment_mode==="self"?"自助选课":data.enrollment_mode==="invite"?"凭码加入":"手动添加学生"}</p>}
      {tab==="lessons" && data.description && <details className="course-intro"><summary>课程简介</summary><p>{data.description}</p></details>}
      {showAccess && (tab==="lessons" || archived) && <div className="access-bar">
        <div>
          <strong>{archived?"已归档":learning?"学习入口已开放":"尚未开课"}</strong>
          <p>{archived?(learning?"仅供复习和查分，已停止招生与提交。":"归档前学习入口未开放，仍可查看历史和成绩。"):staff?
            (learning?"学生只能看到设为可见的内容。":"开放入口不会自动显示隐藏内容。"):
            data.role==="student"?(learning?"按课程进度学习和提交作业。":"学习入口暂未开放，已有成绩仍可查询。"):
            user.id===0?"请先登录后加入课程。":data.enrollment_mode==="manual"?"请联系教学团队添加学生。":data.enrollment_mode==="invite"?"凭课程邀请码加入。":"加入后可在开课时学习。"}</p>
        </div>
        {!staff&&!archived&&data.role==="guest"&&user.id!==0&&data.enrollment_mode==="self"&&<button disabled={busy} onClick={()=>action("join")}>加入课程</button>}
      </div>}
      {problem && <p role="alert">{problem} <button className="quiet" onClick={()=>{setProblem("");setRevision(n=>n+1)}}>刷新课程</button></p>}
      {tab==="lessons"&&data.lessons.length===0&&(staff||learning)&&<p className="course-empty">{canEdit?"还没有课时，可先编排章节或直接新增课时。":"暂无可查看的课时。"}</p>}
      {tab==="lessons" && canEdit && <div className="authoring" key={"tools-"+current?.id}>
        <Chapters course={data} refresh={()=>saved()}/>
        <LessonEditor inspect={inspect} courseRevision={data.revision} course={course} chapters={data.chapters} done={saved}/>
      </div>}
      {!staff&&!archived&&data.role==="guest" && user.id!==0 && data.enrollment_mode==="invite"&&<JoinCode joined={()=>setRevision(n=>n+1)}/>}
      {tab==="history"?<MySubmissions key={course} course={course}/>:tab==="review"&&staff?<Review course={data}/>:tab==="manage"&&staff?<ManageCourse manageMembers={manageMembers} course={data} notice={managementNotice} refresh={refreshManagement} back={back}/>:tab==="grades"?<Grades course={course} staff={staff} plan={canEdit?{detail:data,teacher:manageMembers,refresh:()=>setRevision(n=>n+1)}:undefined}/>:l && <div className="lesson" key={l.id} data-active-lesson={l.id}>
        <h2 className="lesson-heading" tabIndex={-1}>{l.title}</h2>
        <LessonSteps lessons={lessons} index={lessons.indexOf(l)}
          onNavigate={id=>{if(canLeaveEditor())choose("lessons",id)}}/>
        {staff&&<div className="row-preview"><p className="meta">{lessonStatus(data,l)}</p>
          <button type="button" className="quiet" onClick={()=>inspect({id:l.id})}>预览已保存课时</button></div>}
        {canEdit && <LessonEditor inspect={inspect} courseRevision={data.revision} key={l.revision} course={course} chapters={data.chapters} lesson={l} done={saved}/>}
        <LessonMaterial lesson={l}/>
        <Suspense fallback={null}>{canEdit && <BankPicker title={l.title} where={{course,lesson:l.id,courseRevision:data.revision!}} done={()=>setRevision(n=>n+1)}/>}
          {data.choices?.filter(e=>e.lesson_id===l.id).map(e=><ChoiceProblem
            key={e.id+"-"+e.revision} item={e}
            draft={preview ? [] : answers[e.id+":"+e.revision] ?? []}
            onSelect={next=>setAnswers(old=>({...old,[e.id+":"+e.revision]:next}))} courseRevision={data.revision} course={course} edit={canEdit} preview={preview} answerable={!preview&&!archived&&(staff||(learning&&l.is_visible&&e.is_visible))} refresh={()=>setRevision(n=>n+1)}/>)}</Suspense>
        {data.exercises.filter(e=>e.lesson_id===l.id).map(e=><Submission course={course}
          preview={preview} courseRevision={data.revision} key={e.id}
          sid={preview?undefined:runs[e.id]} setSid={id=>setRuns(old=>({...old,[e.id]:id}))}
          language={languages[e.id]} onLanguage={value=>setLanguages(old=>({...old,[e.id]:value}))} exercise={e} archived={archived} canEdit={canEdit} user={user.id} refresh={()=>setRevision(n=>n+1)}/>)}
      </div>}
      </div>
    </div>}
  </main>;
}

function Courses({select, user}: {select:(id:number)=>void; user?:Account}) {
  const [revision, retry] = useState(0);
  const {data,error} = useLoad<Course[]>("/courses",revision);
  return <Catalog courses={data} user={user} select={select} error={error} retry={()=>retry(n=>n+1)} />;
}

export function Classroom(){
  const [bank,setBank]=useState(false);
  const [profile,setProfile]=useState(false);
  const [homeVersion,resetHome]=useState(0);
  const [slot,setSlot]=useState<HTMLDivElement|null>(null);
  const [guest,setGuest]=useState(false),[admin,setAdmin]=useState(false), [notice,setNotice]=useState("");
  const [user,setUser]=useState<Account>(),[boot,setBoot]=useState(true),[error,setError]=useState(""),[course,setCourse]=useState<number>();
  useEffect(()=>{const c=new AbortController();api<Account>("/me","GET",undefined,c.signal).then(u=>{if(!c.signal.aborted)setUser(u);}).catch(e=>{if(!c.signal.aborted && !(e instanceof ApiError&&e.status===401))setError(explain(e));}).finally(()=>{if(!c.signal.aborted)setBoot(false);});return()=>c.abort();},[]);
  const status = window.location.pathname==="/status" && user?.global_role==="admin";
  const title = boot ? "EduOJ" : user?.must_change_password ? "设置新密码" : status ? "集群状态" : bank ? "题库" : profile ? "个人中心" : course ? "课程内容" : admin ? "管理员后台" : user ?
    (user.global_role === "admin" ? "全部课程" : "我的课程") : guest ? "公开课程" : "登录";
  useLayoutEffect(() => { document.title = title === "EduOJ" ? title : title + " · EduOJ"; }, [title]);

  function afterPasswordChange(){
    forgetSession();clearAccount();setNotice("密码已更新，请用新密码重新登录。");
  }
  function clearAccount() {
    setBank(false);
    setProfile(false);
    setAdmin(false);
    setCourse(undefined);
    setGuest(false);
    setUser(undefined);
    setError("");
  }
  async function signOut() {
    try { await logout(); clearAccount(); }
    catch (e) { setError(explain(e)); }
  }
  if(user?.must_change_password)return <div className="classroom">
    <main className="account-page profile-page">
      <h1>设置新密码</h1>
      <p>你正在使用临时密码登录 <strong>{user.username}</strong>。请在「当前密码」中输入临时密码，设置新密码后重新登录。</p>
      <PasswordForm signedOut={afterPasswordChange} username={user.username}/>
      {error&&<p role="alert">{error}</p>}
      <button className="quiet" onClick={signOut}>退出登录</button>
    </main>
  </div>;
  if(status) return <StatusPage cluster/>;
  const visitor: Account = {id:0,username:"",display_name:"",global_role:"guest"};
  return <div className="classroom">
    <SiteHeader courseSlot={setSlot} home={()=>{
      setBank(false);setProfile(false);setAdmin(false);setCourse(undefined);resetHome(n=>n+1);
    }} user={user} guest={guest} admin={admin} boot={boot}
      toggleGuest={()=>{setCourse(undefined);setGuest(!guest);setNotice("");}}
      openBank={bank?undefined:()=>{setProfile(false);setAdmin(false);setCourse(undefined);setBank(true)}}
      openProfile={()=>{setBank(false);setCourse(undefined);setAdmin(false);setProfile(true);}}
      toggleAdmin={()=>{setBank(false);setProfile(false);setCourse(undefined);setAdmin(!admin);}}
      signOut={signOut} />
    {notice && <p className="account-notice" role="status">{notice}</p>}
    {error && <p className="account-notice" role="alert">{error}</p>}
    {boot ? <main role="status">正在读取会话…</main>
      : !user && !guest ? <Login success={u=>{setError("");setNotice("");setUser(u);}}/>
      : user && bank ? <Suspense fallback={<main>打开题库…</main>}><Bank back={()=>setBank(false)}/></Suspense>
      : user && profile ? <Profile user={user} signedOut={afterPasswordChange}
          updated={name=>setUser(old=>old?.id===user.id?{...old,display_name:name}:old)}/>
      : admin && user?.global_role==="admin" ? <>
          <div hidden={course!==undefined}>
            <AdminPanel signedOut={afterPasswordChange} active={course===undefined}
              back={()=>setAdmin(false)} openCourse={setCourse}/>
          </div>
          {course!==undefined&&<CoursePage slot={slot} key={course} course={course} user={user}
            fromAdmin back={()=>setCourse(undefined)}/>}
        </>
      : course ? <CoursePage slot={slot} key={course} course={course} user={user ?? visitor} back={()=>setCourse(undefined)}/>
      : <Courses key={homeVersion} select={setCourse} user={user}/>}
  </div>;
}
