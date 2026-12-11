import { useEffect, useState, type FormEvent } from "react";
import { AdminPanel } from "./AdminPanel";
import Markdown from "react-markdown";
import { Account, api, ApiError, Course, Detail, explain, Grade, forgetSession, login, logout, register, Verdict } from "./api";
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

function Submission({ exercise }: {exercise:Detail["exercises"][number]}) {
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
    <form method="post" onSubmit={submit}><label htmlFor={"code-"+exercise.id}>Python 代码</label><textarea id={"code-"+exercise.id} name="source_code" required spellCheck={false} value={code} onChange={e=>setCode(e.target.value)} rows={7}/>
      <button disabled={busy}>{busy?"正在提交…":"提交判题"}</button></form>
    {error && <p role="alert">{error} {sid && <button className="quiet" onClick={()=>{setError("");setRetry(n=>n+1);}}>刷新结果</button>}</p>}
    {sid && <div aria-live="polite" className="verdict"><strong>提交 #{sid}</strong> · {result?.status??"Pending"}{result?.score!=null && " · "+result.score+" 分"}
      {result?.cases.map(c=><p key={c.case_no}>测试点 {c.case_no}　{c.status}　{c.time_ms} ms　{c.memory_kb} KiB</p>)}</div>}
  </article>;
}

function Grades({ course }: {course:number}) {
  const [revision,setRevision]=useState(0);
  const {data,error}=useLoad<Grade[]>("/courses/"+course+"/gradebook",revision);
  return <div className="panel"><h2>成绩簿</h2><button className="quiet" onClick={()=>setRevision(n=>n+1)}>刷新成绩</button>
    {error && <p role="alert">{error}</p>}
    {data?.length ? <table><thead><tr><th>学生</th><th>题目</th><th>最高分</th></tr></thead><tbody>{data.map(g=><tr key={g.user_id+"-"+g.exercise_id}><td>{g.student}</td><td>{g.title}</td><td>{g.score}</td></tr>)}</tbody></table>:<p>{data?"暂无已评成绩":"正在读取…"}</p>}</div>;
}

function LessonEditor({course,lesson,done}:{course:number;lesson?:Detail["lessons"][number];done:()=>void}){
  const [open,setOpen]=useState(false),[error,setError]=useState(""),[busy,setBusy]=useState(false);
  const [title,setTitle]=useState(lesson?.title??""),[markdown,setMarkdown]=useState(lesson?.content_md??"");
  const [published,setPublished]=useState(lesson?.is_published??false);
  async function save(event:FormEvent){
    event.preventDefault();setBusy(true);setError("");
    const path="/courses/"+course+"/lessons"+(lesson?"/"+lesson.id:"");
    try{
      await api(path,lesson?"PUT":"POST",{title,content_md:markdown,is_published:published,revision:lesson?.revision??0});
      setOpen(false);done();
    }catch(e){setError(explain(e));}finally{setBusy(false);}
  }
  if(!open)return <button className="quiet" onClick={()=>setOpen(true)}>{lesson?"编辑课时":"新增课时"}</button>;
  const key=lesson?.id??"new";
  return <form method="post" aria-label="编辑课时内容" onSubmit={save}>
    <label htmlFor={"title-"+key}>课时标题</label><input id={"title-"+key} name="title" maxLength={160} required value={title} onChange={e=>setTitle(e.target.value)}/>
    <label htmlFor={"md-"+key}>Markdown 正文</label><textarea id={"md-"+key} name="content_md" rows={10} required value={markdown} onChange={e=>setMarkdown(e.target.value)}/>
    <label><input type="checkbox" checked={published} onChange={e=>setPublished(e.target.checked)}/> 设为已发布课时</label>
    {error&&<p role="alert">{error}</p>}<div><button disabled={busy}>保存课时</button> <button className="quiet" type="button" disabled={busy} onClick={()=>setOpen(false)}>取消</button></div>
  </form>;
}

function CoursePage({ course, user, back }: {course:number;user:Account;back:()=>void}) {
  const [revision,setRevision]=useState(0), {data,error}=useLoad<Detail>("/courses/"+course,revision);
  const [grades,setGrades]=useState(false), [busy,setBusy]=useState(false), [problem,setProblem]=useState("");
  async function action(name:string){setBusy(true);setProblem("");try{await api("/courses/"+course+"/"+name,"POST");setRevision(n=>n+1);}catch(e){setProblem(explain(e));}finally{setBusy(false);}}
  return <main><button className="quiet" onClick={back}>← 全部课程</button>{error && <p role="alert">{error}</p>}
    {data && <><h1>{data.title}</h1>
      {data.status==="draft" && (data.role==="teacher"||user.global_role==="admin") && <button disabled={busy} onClick={()=>action("publish")}>发布课程与习题</button>}
      {data.role==="guest" && data.status==="published" && <button disabled={busy} onClick={()=>action("join")}>加入课程</button>}
      {problem && <p role="alert">{problem}</p>}
      {data.role!=="guest" && <nav className="tabs"><button aria-pressed={!grades} onClick={()=>setGrades(false)}>课程内容</button><button aria-pressed={grades} onClick={()=>setGrades(true)}>成绩簿</button></nav>}
      {!grades && (data.role==="teacher"||user.global_role==="admin") && <LessonEditor course={course} done={()=>setRevision(n=>n+1)}/>}
      {grades?<Grades course={course}/>:data.lessons.map(l=><div className="panel lesson" key={l.id}>
        <h2>{l.title}</h2>{(data.role==="teacher"||user.global_role==="admin") && <LessonEditor key={l.revision} course={course} lesson={l} done={()=>setRevision(n=>n+1)}/>}
        {l.content_md?<Markdown skipHtml>{l.content_md.replace(/^# [^\n]+\n/,"")}</Markdown>:<p>加入课程后可阅读。</p>}
        {data.exercises.filter(e=>e.lesson_id===l.id).map(e=><Submission key={e.id} exercise={e}/>)}</div>)}</>}
  </main>;
}

function Courses({select}:{select:(id:number)=>void}){
  const {data,error}=useLoad<Course[]>("/courses");
  return <main><h1>课程</h1>{error&&<p role="alert">{error}</p>}{!data&&!error&&<p>正在读取课程…</p>}
    <div className="catalog">{data?.map(c=><button className="card" key={c.id} onClick={()=>select(c.id)}><small>{c.status==="draft"?"待发布":c.role==="guest"?"开放选课":"我的课程"}</small><strong>{c.title}</strong><span>进入课程 →</span></button>)}</div>
    {data?.length===0&&<p>暂无已发布课程。</p>}</main>;
}
export function Classroom(){
  const [admin,setAdmin]=useState(false), [notice,setNotice]=useState("");
  const [user,setUser]=useState<Account>(),[boot,setBoot]=useState(true),[error,setError]=useState(""),[course,setCourse]=useState<number>();
  useEffect(()=>{const c=new AbortController();api<Account>("/me","GET",undefined,c.signal).then(u=>{if(!c.signal.aborted)setUser(u);}).catch(e=>{if(!c.signal.aborted && !(e instanceof ApiError&&e.status===401))setError(explain(e));}).finally(()=>{if(!c.signal.aborted)setBoot(false);});return()=>c.abort();},[]);
  return <div className="classroom"><header><a href="/">EduOJ</a><nav><a href="/status">集群状态</a>{user && <>{user.global_role==="admin" && <button className="quiet" onClick={()=>setAdmin(v=>!v)}>{admin?"课程首页":"管理员后台"}</button>}<span>{user.display_name}</span><button className="quiet" onClick={async()=>{try{await logout();setAdmin(false);setUser(undefined);setCourse(undefined);setError("");}catch(e){setError(explain(e));}}}>退出</button></>}</nav></header>
    {notice && <p role="status">{notice}</p>}{error&&<p role="alert">{error}</p>}{boot?<main>正在读取会话…</main>:!user?<Login success={u=>{setError("");setNotice("");setUser(u);}}/>:admin && user.global_role==="admin"?<AdminPanel signedOut={()=>{forgetSession();setUser(undefined);setCourse(undefined);setAdmin(false);setNotice("密码已更新，请用新密码重新登录。");}}/>:course?<CoursePage course={course} user={user} back={()=>setCourse(undefined)}/>:<Courses select={setCourse}/>}</div>;
}
