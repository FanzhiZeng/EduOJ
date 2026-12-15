import { useLoad } from "./useLoad";
import { lazy, Suspense, useEffect, useLayoutEffect, useRef, useState, type FormEvent } from "react";
import { Grades } from "./Grades";
import { MySubmissions } from "./MySubmissions";
import {TeachingDesk,initialDesk,type DeskState} from "./TeachingDesk";
import { watchSubmission } from "./watchSubmission";
import { Testcases } from "./Testcases";
import { StatusPage } from "../pages/StatusPage";
import { AdminPanel, Profile, PasswordForm } from "./AdminPanel";
import Markdown from "react-markdown";
import { Account, api, ApiError, Course, Detail, explain, forgetSession, login, logout, register, Verdict } from "./api";
import { binary } from "./api";
import { JoinCode } from "./Management";
import type { Format } from "./Courseware";
const Programming=lazy(()=>import("./Programming").then(m=>({default:m.Programming})));
const Bank=lazy(()=>import("./Bank").then(m=>({default:m.Bank})));
const BankPicker=lazy(()=>import("./Bank").then(m=>({default:m.BankPicker})));
const ReferenceActions=lazy(()=>import("./Bank").then(m=>({default:m.ReferenceActions})));
const Statement=lazy(()=>import("./Statement").then(m=>({default:m.Statement})));
const ChoiceProblem=lazy(()=>import("./Choices").then(m=>({default:m.ChoiceProblem})));
const FileReaderView=lazy(()=>import("./Courseware").then(m=>({default:m.FileLesson})));
const Slides=lazy(()=>import("./Slides"));
import {formats as formatNames} from "./lessonFormats";
import "./classroom.css";
import { Catalog, SiteHeader } from "./Catalog";
import "./catalog.css";
import { createPortal } from "react-dom";
import { canLeaveEditor, CourseOutline, ChapterPath, LessonSteps, orderedLessons, type View } from "./CourseOutline";
import type { Language } from "./api";
import "./workspace.css";
import "./teacher.css";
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
    if(exercise.purpose==="graded"&&!confirm(exercise.is_visible?"隐藏后此作业将暂不计入总分，确认继续？":"若上级可见，将按已有最高有效分恢复计分。继续？"))return;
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
  const [teacherId,setTeacherId]=useState(target.id);
  const [studentId,setStudentId]=useState<number>();
  const [request,reload]=useState(0);
  const student=studentId!==undefined;
  const id=studentId??teacherId;
  const unsaved=!!target.draft&&id===target.id&&!data.lessons.some(item=>item.id===id);
  // A student preview uses only the saved, authorized projection. Keep the
  // teacher's position and file selection separate, even while loading.
  const view=useLoad<Detail>("/courses/"+data.id+"?view=student",request,student&&!unsaved);
  const source=student ? (view.data?.role==="student"&&view.data.id===data.id?view.data:undefined) : data;
  const lessons=!source?[]:orderedLessons(!student&&target.draft?{...source,lessons:[
    ...source.lessons.filter(item=>item.id!==target.id),target.draft
  ]}:source);
  const l=lessons.find(item=>item.id===id);
  function switchView(){
    if(student)setStudentId(undefined);
    else {reload(n=>n+1);setStudentId(teacherId)}
  }
  useLayoutEffect(()=>{
    const el=dialog.current!;
    el.showModal();
    return ()=>el.close();
  },[]);
  useLayoutEffect(()=>{if(dialog.current)dialog.current.scrollTop=0},[id,student]);
  return <dialog ref={dialog} className="lesson-preview" aria-label={student?"学生课时预览":"教师课时预览"}
    onCancel={e=>{e.preventDefault();close()}}>
    <div className="preview-head">
      <div className="preview-actions">
        <strong>{student?"学生预览":"教师预览"} · 只读</strong>
        <button className="preview-switch" type="button" onClick={switchView}>
          {student?"返回教师预览":"学生预览"}
        </button>
        <button className="quiet" type="button" onClick={close}>{target.draft?"返回编辑":"返回课程"}</button>
      </div>
      {l&&<LessonSteps lessons={lessons} index={lessons.indexOf(l)} onNavigate={student?setStudentId:setTeacherId}/>}
    </div>
    {student&&unsaved?<p role="status">新课时尚未保存，学生暂时看不到。保存后可查看学生预览。</p>
     :student&&view.refreshing?<p role="status">正在读取学生可见内容…</p>
     :student&&!source?<p role="alert">{view.error||"无法读取学生预览。"} <button type="button" className="quiet" onClick={()=>reload(n=>n+1)}>重试</button></p>
     :l&&source?<article className="lesson" key={(student?"student-":"teacher-")+l.id}>
      <small>{student?"仅显示学生可见的已保存内容。":target.draft&&l.id===target.id?"草稿仅供教师查看，学生预览使用已保存版本。":"教师预览包含隐藏内容。"}</small>
      <ChapterPath data={source} lessons={lessons} lesson={l}/>
      <h2 className="lesson-heading" aria-live="polite">{l.title||"未命名课时"}</h2>
      <LessonMaterial lesson={l} file={!student&&l.id===target.id?target.file:undefined} inspect={!student}/>
      {source.choices?.filter(q=>q.lesson_id===id).map(q=>
        <Suspense key={q.id} fallback={<p>加载习题…</p>}>
          <ChoiceProblem item={q} draft={[]} onSelect={()=>{}} course={data.id} edit={false}
            preview answerable={false} refresh={()=>{}}/>
        </Suspense>)}
      {source.exercises.filter(q=>q.lesson_id===id).map(q=>
        <article className="problem" key={q.id}><h3>{q.title}</h3>
          <Suspense fallback={<p>读取题面…</p>}><Statement text={q.prompt_md} samples={q.samples}/></Suspense>
        </article>)}
    </article>:<p role="status">{student?(source?.learning_open===false?"学习入口尚未开放，学生暂时看不到此课时。":"此课时对学生不可见。"):"此课时已不可用，请返回课程。"}</p>}
  </dialog>
}

type LessonEditorProps = {
  inspect:(target:PreviewTarget)=>void;
  course:number;
  courseRevision?:number;
  chapters?:Detail["chapters"];
  lesson?:Detail["lessons"][number];
  data:Detail;
  initialChapter:number;
  refreshing:boolean;
  referenced:()=>void;
  done:(saved?:number)=>void;
};

function LessonForm({data,refreshing,course,courseRevision,lesson,initialChapter,referenced,chapters,done,close,inspect}:LessonEditorProps & {close:()=>void}){
  // Only the course revision advances when a question is attached. Keep
  // the original lesson revision so concurrent edits cannot be overwritten.
  const [original]=useState(lesson);
  const [chapter,setChapter]=useState(initialChapter);
  const endOf=(chapterId:number)=>Math.max(0,...data.lessons.filter(l=>(l.chapter_id??0)===chapterId).map(l=>l.sort_order??0))+10;
  const [order,setOrder]=useState(()=>String(original?.sort_order??(initialChapter?endOf(initialChapter):10)));
  const manualOrder=useRef(false);
  const [error,setError]=useState(""),[busy,setBusy]=useState(false);
  const [title,setTitle]=useState(lesson?.title??""),[markdown,setMarkdown]=useState(lesson?.content_md??"");
  const [visible,setVisible]=useState(lesson?.is_visible??false);
  const [material,setMaterial]=useState(lesson?.asset_visible??false);
  const [kind,setKind]=useState<Format>(lesson?.content_type??"markdown"),[asset,setAsset]=useState(lesson?.asset_id??null);
  const [file,setFile]=useState<File>(),[preview,setPreview]=useState(lesson?.is_free_preview??false);
  const extension=kind==="docx"?".docx":kind==="slide_pdf"?".pdf":".pptx";
  const textKind=kind==="markdown"||kind==="slide_md";
  async function save(event:FormEvent){
    event.preventDefault();if(event.target!==event.currentTarget||refreshing||busy)return;setBusy(true);setError("");
    const openAfterSave=(event.nativeEvent as SubmitEvent).submitter?.getAttribute("value")==="preview";
    const fields=new FormData(event.currentTarget as HTMLFormElement);
    const prior=original?.effective_visible??original?.is_visible;
    const now=visible&&(!chapter||chapters?.some(ch=>ch.id===chapter&&ch.is_visible));
    const graded=[...data.choices??[],...data.exercises].filter(q=>q.lesson_id===original?.id&&q.is_visible&&q.purpose==="graded");
    if(original&&!!prior!==!!now&&graded.length){
      const points=graded.reduce((sum,q)=>sum+(q.max_score??0),0);
      if(!confirm("涉及 "+graded.length+" 道计分作业，课程满分将"+(now?"增加":"减少")+points+" 分。"+
        (now?"恢复后按已有最高有效分计算。":"历史记录保留。")+"确认继续？")){setBusy(false);return}
    }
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
      const saved=await api<{id:number}>(path,lesson?"PUT":"POST",{title,content_md:textKind?markdown:"",is_visible:visible,asset_visible:material,course_revision:courseRevision,revision:original?.revision??0,
        content_type:kind,asset_id:assetId,is_free_preview:preview,create_default_chapter:!lesson&&!chapters?.length?true:undefined,chapter_id:Number(fields.get("chapter"))||null,sort_order:Number(fields.get("order"))});
      done(saved?.id);
      if(openAfterSave&&saved?.id)inspect({id:saved.id});
    }catch(e){setError(explain(e));}finally{setBusy(false);}
  }
  function previewDraft(form:HTMLFormElement){
    if(file&&(!file.name.toLowerCase().endsWith(extension)||file.size>30*1024*1024)){
      setError("请选择 30 MiB 以内的 "+extension+" 文件");return;
    }
    setError("");
    const fields=new FormData(form);
    const id=lesson?.id??Number.MAX_SAFE_INTEGER;
    inspect({id,file,draft:{id,title,content_type:kind,content_md:textKind?markdown:null,
      revision:lesson?.revision??0,is_visible:visible,asset_visible:material,asset_id:asset??undefined,
      filename:file?.name??lesson?.filename,chapter_id:Number(fields.get("chapter"))||undefined,
      sort_order:Number(fields.get("order"))}});
  }
  const key=lesson?.id??"new";
  return <form method="post" className="dt-form" aria-label="编辑课时内容" onSubmit={save}>
    <div className="dt-row dt-title">
      <h2>{lesson?"编辑课时":"新增课时"}</h2>
      <div className="lesson-form-actions">
        <button className="quiet dt-outline" type="button" disabled={busy} onClick={e=>previewDraft(e.currentTarget.form!)}>预览课时</button>
        <button disabled={busy||refreshing}>保存课时</button>
        <button disabled={busy||refreshing} className="quiet dt-outline" value="preview">保存并预览</button>
      </div>
    </div>
    {error&&<p role="alert">{error} <button type="button" className="quiet" onClick={()=>{if(canLeaveEditor())done()}}>刷新课程</button></p>}
    <fieldset disabled={busy} className="dt-form-layout">
    <div className="dt-block">
      <h3>课时信息</h3>
      <label htmlFor={"title-"+key}>课时标题</label><input id={"title-"+key} name="title" maxLength={160} required value={title} onChange={e=>setTitle(e.target.value)}/>
      <div className="dt-fields">
        <label>所属章节<select name="chapter" value={chapter||""} onChange={e=>{
          const ch=Number(e.target.value);
          setChapter(ch);
          if(!manualOrder.current)setOrder(String(ch===initialChapter&&original?original.sort_order??0:endOf(ch)));
        }}>{!lesson&&!chapters?.length?<option value="">默认章节（保存时创建）</option>:lesson&&!lesson.chapter_id?<option value="">未分章</option>:null}{chapters?.map(c=><option key={c.id} value={c.id}>{c.title}</option>)}</select></label>
        <label>课时排序号<input required type="number" name="order" value={order} onChange={e=>{manualOrder.current=true;setOrder(e.target.value)}}/></label>
      </div>
    </div>
    <section className="dt-block dt-material">
    <h3>课件内容</h3>
    <label>课时格式<select value={kind} onChange={e=>{setKind(e.target.value as Format);setAsset(null);setFile(undefined);}}>{Object.entries(formatNames).map(([k,v])=><option key={k} value={k}>{v}</option>)}</select></label>
    {textKind?<><label htmlFor={"md-"+key}>Markdown 正文</label><textarea id={"md-"+key} name="content_md" rows={10} required value={markdown} onChange={e=>setMarkdown(e.target.value)}/>{kind==="slide_md"&&<small>用单独一行的 --- 分页。</small>}
      <details><summary>正文预览</summary><Markdown skipHtml>{markdown}</Markdown></details></>:
      <label>课件文件（最大 30 MiB）<input key={kind} type="file" required={!asset} accept={extension} onChange={e=>{setError("");setFile(e.target.files?.[0])}}/>{asset&&lesson?.filename&&<small>{lesson.filename}</small>}</label>}
    </section>
    <section className="dt-block dt-flags">
    <h3>学生可见范围</h3>
    <label><input type="checkbox" checked={preview} onChange={e=>setPreview(e.target.checked)}/> 允许未选课用户试看</label>
    <label><input type="checkbox" checked={visible} onChange={e=>setVisible(e.target.checked)}/> 课时可见</label>
    <label><input type="checkbox" checked={material} onChange={e=>setMaterial(e.target.checked)}/> 课件可见</label>
    <small>隐藏课件保留本课时的习题。隐藏课时会同时隐藏其下的课件和习题。</small>
    <small>仅公开且已开课的可见课件允许游客只读试看。</small>
    <p className="dt-note">{!visible?"课时已隐藏。":chapter&&chapters?.some(ch=>ch.id===chapter&&!ch.is_visible)?"所属章节已隐藏，学生暂不可见。":material?"课时及课件已设为可见。":"课件已隐藏，习题单独设置。"}</p>
    </section>
    <section className="dt-block dt-hint"><h3>随堂习题</h3>
      {lesson?<><small>习题设置即时生效，不影响未保存的正文。</small>
        <Suspense fallback={null}><BankPicker title={lesson.title} courseTitle={data.title} where={{course,lesson:lesson.id,courseRevision:courseRevision!}} done={referenced}/></Suspense></>:
        <small>保存课时后，展开课时即可从题库添加习题。</small>}
    </section>
    </fieldset>
    <div className="dt-actions dt-end">
      <button className="quiet" type="button" disabled={busy} onClick={()=>{if(canLeaveEditor())close()}}>取消</button>
      <button className="quiet dt-outline" type="button" disabled={busy||refreshing} onClick={e=>e.currentTarget.form?.requestSubmit()}>保存更改</button>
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
  const [desk,setDesk]=useState<DeskState>(initialDesk);
  const {data,error,refreshing}=useLoad<Detail>("/courses/"+course+(preview?"?view=student":""),revision,true,!!desk.editor&&!preview);
  const [tab,setTab]=useState<View>("lessons");
  // A successful PATCH reloads the authorized course and remounts ManageCourse.
  const [managementNotice,setManagementNotice]=useState("");
  function refreshManagement(notice="") {
    setManagementNotice(notice);
    setRevision(n=>n+1);
  }
  const positionKey = "eduoj:lesson:"+user.id+":"+course;
  const [selected,setSelected] = useState<number|undefined>(()=>{
    try { return user.id ? Number(localStorage.getItem(positionKey)??sessionStorage.getItem(positionKey))||undefined : undefined; }
    catch { return undefined; }
  });
  useEffect(()=>{
    if(!preview&&error){
      try{localStorage.removeItem(positionKey);sessionStorage.removeItem(positionKey)}catch{/* unavailable */}
      setDesk(initialDesk);setAnswers({});setRuns({});setLanguages({});inspect(undefined);
    }
  },[error,positionKey,preview]);
  const [inspection,inspect]=useState<PreviewTarget>();
  const [previewChapter,setPreviewChapter]=useState<number>();
  const [previewLesson,setPreviewLesson] = useState<number>();
  const [answers,setAnswers] = useState<Record<string,number[]>>({});
  const [runs,setRuns] = useState<Record<number,number>>({});
  const [languages,setLanguages] = useState<Record<number,Language>>({});
  const lessons = data ? orderedLessons(data).filter(l=>!preview||previewChapter===undefined||(l.chapter_id??0)===previewChapter) : [];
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
      if(current&&user.id&&data.role!=="guest"&&data.role==="student")localStorage.setItem(positionKey,String(current.id));
      else localStorage.removeItem(positionKey);
      if(current&&user.id&&(data.role!=="guest"||user.global_role==="admin"))sessionStorage.setItem(positionKey,String(current.id));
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
    if(!learning){
      const lessons=data.lessons.filter(l=>l.effective_visible??l.is_visible);
      const assets=lessons.filter(l=>l.asset_visible&&(l.asset_id||l.content_md?.trim())).length;
      const questions=[...data.choices??[],...data.exercises].filter(q=>q.effective_visible).length;
      if(!window.confirm("开课后学生可见 "+lessons.length+" 个课时、"+assets+" 份课件、"+questions+" 道习题。"+(!assets&&!questions?"当前暂无可学习内容。":"")+"不会自动公开隐藏内容。确认开始授课？"))return;
    }
    if(learning&&!window.confirm("关闭后学生将暂停学习和提交，历史成绩保留。确认关闭？"))return;
    setBusy(true);setProblem("");
    try{
      await api("/courses/"+course+"/learning-access","PATCH",{learning_open:!learning,revision:data.revision});
      setRevision(n=>n+1);
    }catch(e){setProblem(explain(e))}finally{setBusy(false)}
  }
  async function action(name:string){setBusy(true);setProblem("");try{await api("/courses/"+course+"/"+name,"POST");setRevision(n=>n+1);}catch(e){setProblem(explain(e));}finally{setBusy(false);}}
  useEffect(()=>{
    if(!preview&&data&&!staff){setDesk(initialDesk);inspect(undefined);setManagementNotice("");setTab("lessons")}
  },[data,preview,staff]);
  function activities(l:Lesson,editing:boolean){
    if(!data)return null;
    return <>
        <Suspense fallback={null}>{canEdit && !editing && <BankPicker courseTitle={data.title} title={l.title} where={{course,lesson:l.id,courseRevision:data.revision!}} done={()=>setRevision(n=>n+1)}/>}
          {data.choices?.filter(e=>e.lesson_id===l.id).map(e=><ChoiceProblem
            key={e.id+"-"+e.revision} item={e}
            draft={preview ? [] : answers[e.id+":"+e.revision] ?? []}
            onSelect={next=>setAnswers(old=>({...old,[e.id+":"+e.revision]:next}))} courseRevision={data.revision} course={course} edit={canEdit} preview={preview} answerable={!preview&&!archived&&(staff||(learning&&l.is_visible&&e.is_visible))} refresh={()=>setRevision(n=>n+1)}/>)}</Suspense>
        {data.exercises.filter(e=>e.lesson_id===l.id).map(e=><Submission course={course}
          preview={preview} courseRevision={data.revision} key={e.id}
          sid={preview?undefined:runs[e.id]} setSid={id=>setRuns(old=>({...old,[e.id]:id}))}
          language={languages[e.id]} onLanguage={value=>setLanguages(old=>({...old,[e.id]:value}))} exercise={e} archived={archived} canEdit={canEdit} user={user.id} refresh={()=>setRevision(n=>n+1)}/>)}
    </>;
  }
  const heading = <>
    <button className="quiet course-back" aria-label={fromAdmin?"← 课程管理":"← 全部课程"} title={fromAdmin?"返回课程管理":"返回课程首页"}
      onClick={()=>{if(canLeaveEditor()) back()}}>←{staff&&<span>{fromAdmin?" 课程管理":" 全部课程"}</span>}</button>
    {staff?<span className="dt-header-title">{data?.title}</span>:<h1 title={data?.title}>{data?.title ?? "课程"}</h1>}
  </>;
  return <main className={"workspace"+(staff?" teaching":"")} onChangeCapture={event=>{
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
      <button onClick={()=>{
        setDesk(prev=>({...prev,focus:prev.active?"lesson-"+prev.active:"desk-start"}));
        setPreviewChapter(undefined);setPreview(false)
      }}>返回教学工作台</button>
      <p>按在籍学生的权限显示课件和题目。预览中不加载个人记录、测试点或提交工具。</p>
    </div>}
    {problem&&<p role="alert">{problem} <button className="quiet" onClick={()=>{setProblem("");setRevision(n=>n+1)}}>刷新课程</button></p>}
    {data && staff && <TeachingDesk key={data.role} data={data} selectedId={current?.id} state={desk} update={next=>{if(next.section!==desk.section||next.editor!==desk.editor||next.focusedChapter!==desk.focusedChapter)setManagementNotice("");setDesk(next)}}
      admin={user.global_role==="admin"} teacher={manageMembers} archived={archived} learning={learning}
      back={back} notice={managementNotice} refresh={refreshManagement} busy={busy||!!refreshing}
      inspect={id=>inspect({id})} select={setSelected}
      preview={(id,ch)=>{setProblem("");setPreviewChapter(ch);setPreviewLesson(id);setPreview(true);setTab("lessons")}}
      access={()=>void access()}
      renderEditor={(lesson,chapter,finish)=>
        <LessonForm key={lesson?.id??"new"} inspect={inspect} refreshing={refreshing||!!error} data={data} initialChapter={chapter}
          courseRevision={data.revision} course={course} chapters={data.chapters} lesson={lesson}
          close={()=>finish()} referenced={()=>refreshManagement("习题已引用，默认隐藏。")} done={id=>{if(id===undefined){finish();refreshManagement();return}finish(id)}}/>}
      renderBody={(lesson,editing)=><div className="lesson" data-active-lesson={lesson.id}>
        {!editing&&<><p className="meta">{lessonStatus(data,lesson)}</p><LessonMaterial lesson={lesson}/></>}
        {activities(lesson,editing)}
      </div>}/>}
    {data && !staff && <div className="learning-layout">
      <CourseOutline data={data} lessons={lessons} current={current} view={tab}
        preview={preview} staff={staff} choose={choose}/>
      <div className="learning-content" tabIndex={-1} ref={content}>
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
      {tab==="lessons"&&lessons.length===0&&learning&&<p className="course-empty">暂无可查看的课时。</p>}
      {!staff&&!archived&&data.role==="guest" && user.id!==0 && data.enrollment_mode==="invite"&&<JoinCode joined={()=>setRevision(n=>n+1)}/>}
      {tab==="history"?<MySubmissions key={course} course={course}/> :tab==="grades"?<Grades course={course} staff={false}/>:l && <div className="lesson" key={l.id} data-active-lesson={l.id}>
        <ChapterPath data={data} lessons={lessons} lesson={l}/>
        <h2 className="lesson-heading" tabIndex={-1}>{l.title}</h2>
        <LessonSteps lessons={lessons} index={lessons.indexOf(l)}
          onNavigate={id=>{if(canLeaveEditor())choose("lessons",id)}}/>
        <LessonMaterial lesson={l}/>
        {activities(l,false)}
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
    if(user)for(const storeName of ["localStorage","sessionStorage"] as const){
      try{
        const store=window[storeName];
        for(const key of Object.keys(store))if(key.startsWith("eduoj:lesson:"+user.id+":"))store.removeItem(key)
      }catch{ /* Storage may be disabled. */ }
    }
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
      openBank={bank?undefined:()=>{setProfile(false);setBank(true)}}
      openProfile={()=>{setBank(false);setCourse(undefined);setAdmin(false);setProfile(true);}}
      toggleAdmin={()=>{setBank(false);setProfile(false);setCourse(undefined);setAdmin(!admin);}}
      signOut={signOut} />
    {notice && <p className="account-notice" role="status">{notice}</p>}
    {error && <p className="account-notice" role="alert">{error}</p>}
    {admin&&user?.global_role==="admin"&&<div hidden={course!==undefined||bank}>
      <AdminPanel signedOut={afterPasswordChange} active={course===undefined&&!bank}
        back={()=>setAdmin(false)} openCourse={setCourse}/>
    </div>}
    {boot ? <main role="status">正在读取会话…</main>
      : !user && !guest ? <Login success={u=>{setError("");setNotice("");setUser(u);}}/>
      : user && bank ? <Suspense fallback={<main>打开题库…</main>}><Bank back={()=>setBank(false)}/></Suspense>
      : user && profile ? <Profile user={user} signedOut={afterPasswordChange}
          updated={name=>setUser(old=>old?.id===user.id?{...old,display_name:name}:old)}/>
      : admin && user?.global_role==="admin" ? (course!==undefined&&<CoursePage slot={slot} key={course} course={course} user={user}
            fromAdmin back={()=>setCourse(undefined)}/>)
      : course ? <CoursePage slot={slot} key={course} course={course} user={user ?? visitor} back={()=>setCourse(undefined)}/>
      : <Courses key={homeVersion} select={setCourse} user={user}/>}
  </div>;
}
