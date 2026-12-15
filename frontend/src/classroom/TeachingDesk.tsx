import {useEffect,useLayoutEffect,useRef,useState,type ReactNode} from "react";
import {api,explain,type Detail} from "./api";
import {canLeaveEditor,orderedLessons} from "./CourseOutline";
import {CourseCover} from "./CourseCover";
import {Grades} from "./Grades";
import {GradingPlan} from "./GradingPlan";
import {ManageCourse} from "./Management";
import {MySubmissions} from "./MySubmissions";
import {Review} from "./Review";
import {formats} from "./lessonFormats";


type Lesson=Detail["lessons"][number];
type Chapter=NonNullable<Detail["chapters"]>[number];
type Section="content"|"members"|"grades"|"review"|"history"|"info"|"enroll"|"rules";
export type DeskState={
 section:Section;
 expanded?:number[];
 focusedChapter?:number;
 active?:number;
 editor?:{id?:number;chapter:number};
 focus?:string;
};
export const initialDesk:DeskState={section:"content"};
type Props={
 data:Detail; admin:boolean; teacher:boolean; archived:boolean; learning:boolean;
 state:DeskState; update:(next:DeskState)=>void; back:()=>void;
 refresh:(notice?:string)=>void;notice:string;busy:boolean;
 inspect:(id:number)=>void; preview:(id?:number,chapter?:number)=>void; access:()=>void;
 selectedId?:number; select:(id:number)=>void;
 renderEditor:(lesson:Lesson|undefined,chapter:number,close:(id?:number)=>void)=>ReactNode;
 renderBody:(lesson:Lesson,editing:boolean)=>ReactNode;
};

const paths={
 book:'M12 6C9 4 5 4 2 5v14c4-1 7-1 10 1 3-2 6-2 10-1V5c-3-1-7-1-10 1v14',
 people:'M3 20v-2a5 5 0 0 1 5-5h3a5 5 0 0 1 5 5v2 M9.5 3a3.5 3.5 0 1 1 0 7 3.5 3.5 0 1 1 0-7 M16 4a3 3 0 0 1 0 6m1 4q4 1 4 6',
 grades:'M3 3v18h18 M8 16v-5m5 5V5m5 11V8',
 review:'M8 4H5v17h14V4h-3 M8 2h8v5H8z M8 14l3 3 5-6',
 info:'M4 4h16v16H4z M8 9h8M8 14h5',
 settings:'M3 7h4m4 0h10M3 17h10m4 0h4 M7 5h4v4H7z M13 15h4v4h-4z',
 rule:'M6 3h12v18H6z M9 7h6m-6 4h.1m3 0h.1m3 0h.1M9 15h.1m3 0h.1m3 0h.1',
 add:'M12 5v14M5 12h14',down:'M6 9l6 6 6-6',right:'M9 6l6 6-6 6',back:'M20 12H4m7-7-7 7 7 7',
 fold:'M5 3h14M5 21h14M9 7l3 3 3-3M9 17l3-3 3 3',unfold:'M5 3h14M5 21h14M9 10l3-3 3 3M9 14l3 3 3-3',
 eye:'M2 12Q12-4 22 12Q12 28 2 12 M9 12a3 3 0 1 0 6 0 3 3 0 1 0-6 0',
 hide:'M3 3l18 18 M8 5Q16 1 22 12l-3 4M5 7l-3 5q6 10 14 7 M10 10a3 3 0 0 0 4 4',
 lock:'M5 10h14v11H5z M8 10V7a4 4 0 0 1 8 0v3M12 15v2',
 globe:'M2 12a10 10 0 1 0 20 0 10 10 0 1 0-20 0 M2 12h20 M12 2q-9 10 0 20 9-10 0-20',
 edit:'M15 5l4 4M4 20l5-1L21 7l-4-4L5 15z',
 dots:'M5 12h.01M12 12h.01M19 12h.01',
 doc:'M6 2h8l5 5v15H5V2h1 M13 3v6h6M9 13h6M9 17h4',
 code:'M8 7l-6 5 6 5m8-10 6 5-6 5M14 4l-4 16',
 slides:'M3 4h18v13H3zM12 17v5m-5 0 5-4 5 4 M9 8l6 3-6 3z',
 menu:'M3 6h18M3 12h18M3 18h18',check:'M4 12l5 5L20 6',close:'M6 6l12 12M6 18 18 6',
 bank:'M3 5l9-3 9 3-9 4zM3 11l9 4 9-4M3 17l9 4 9-4',
 upload:'M12 16V3m-5 5 5-5 5 5M3 15v6h18v-6',
 play:'M6 4l13 8-13 8z',pause:'M8 5v14M16 5v14',reset:'M3 4v6h6M4 10a8 8 0 1 1 2 8',
 grid:'M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z'
};

type Icon=keyof typeof paths;
function Glyph({name}:{name:Icon}){
 return <svg aria-hidden="true" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor"
   strokeWidth={name==="dots"?3.6:1.8} strokeLinecap="round" strokeLinejoin="round"><path d={paths[name]}/></svg>;
}
const links:[Section,string,Icon][]=[
 ["content","课程内容","book"],["members","课程成员","people"],["grades","成绩簿","grades"],["review","提交审阅","review"],
 ["info","基本信息","info"],["enroll","选课与展示","settings"],["rules","计分规则","rule"]
];

function Dialog({title,children,close,drawer=false}:{title:string;children:ReactNode;close:()=>void;drawer?:boolean}){
 const ref=useRef<HTMLDialogElement>(null);
 useLayoutEffect(()=>{const el=ref.current!;el.showModal();return ()=>el.close()},[]);
 return <dialog className={"desk-dialog"+(drawer?" desk-drawer":"")} aria-label={title} ref={ref}
    onCancel={e=>{e.preventDefault();close()}}>
    <div className="dt-row"><h2>{title}</h2><button className="quiet dt-icon" aria-label="关闭" onClick={close}><Glyph name="close"/></button></div>
    {children}
 </dialog>
}

export function TeachingDesk(props:Props){
 const {data,admin,teacher,archived,learning,state,update,refresh,notice,back}=props;
 const [drawer,setDrawer]=useState(false);
 const [chapter,setChapter]=useState<Partial<Chapter>>();
 const [mutating,setMutating]=useState(false);
 const [error,setError]=useState("");
 const [menu,setMenu]=useState<Lesson>();
 const busy=mutating||props.busy;
 const chapters=data.chapters??[];
 const lessons=orderedLessons(data);
 const exercises=[...data.choices??[],...data.exercises];
 const groups=[...(lessons.some(l=>!l.chapter_id)?[{id:0,title:"未分章",is_visible:true,sort_order:0,is_free_preview:false}]:[]),...chapters];
 const focused=groups.find(g=>g.id===state.focusedChapter);
 const selectedChapter=lessons.find(l=>l.id===props.selectedId)?.chapter_id;
 const expanded=state.expanded??[0,selectedChapter??chapters[0]?.id??0];
 const [reasonText,setReasonText]=useState("");
 const allOpen=groups.every(c=>expanded.includes(c.id));
 const section=state.section;
 const editing=state.editor&&!archived?state.editor:undefined;
 const edited=lessons.find(l=>l.id===editing?.id);
 const active=lessons.find(l=>l.id===state.active);
 const audience=archived?"停止招生":data.enrollment_mode==="self"?"自助选课":data.enrollment_mode==="invite"?"凭码加入":"手动添加学生";
 const label=admin?"平台管理员":teacher?"本课教师":"本课助教";
 const status=<span className={"dt-state"+(archived?" past":learning?" live":"")}>{archived?"已归档":learning?"授课中":"未开课"}</span>;
 const empty=!groups.length;
 const waiting=useRef(false);
 const pane=useRef<HTMLDivElement>(null);
 function leave(){return !busy&&canLeaveEditor()}
 function go(dest:Section){
   setDrawer(false);
   if(dest===section&&!editing)return;
   if(!leave())return;
   setError("");update({...state,section:dest,editor:undefined,focus:"desk-start"});
 }
 function start(l?:Lesson,ch=0){
   if(!leave()||archived)return;
   setError("");setReasonText("");
   update({...state,editor:{id:l?.id,chapter:l?.chapter_id??ch},focus:"desk-start"});
 }
 function finish(id?:number){
   const target=id??editing?.id;
   update({...state,editor:undefined,active:state.active===target?target:undefined,focus:target?"lesson-"+target:"desk-start"});
   if(id){props.select(id);refresh("课时已保存。")}
 }
 useLayoutEffect(()=>{
   if(!state.focus||props.busy)return;
   const id=Number(state.focus.split("-")[1]);
   const dest=lessons.find(l=>l.id===id)?.chapter_id??0;
   if(state.focus.startsWith("lesson-")&&lessons.some(l=>l.id===id)&&focused&&focused.id!==dest){
     update({...state,focusedChapter:dest,expanded:Array.from(new Set([...expanded,dest]))});return
   }
   if(state.focus.startsWith("lesson-")&&lessons.some(l=>l.id===id)&&!expanded.includes(dest)){
     update({...state,expanded:[...expanded,dest]});return
   }
   const el=document.getElementById(state.focus)??pane.current;
   el?.focus({preventScroll:true});
   el?.scrollIntoView?.({block:el===pane.current?"start":"nearest"});
   update({...state,focus:undefined})
 },[state.focus,state.expanded,props.busy,data]);
 useEffect(()=>{
   if(archived&&state.editor)update({...state,editor:undefined});
 },[archived]);
 function navigation(){
   return <nav className="dt-nav" aria-label="教学管理">
     <div className="dt-card">
       <CourseCover course={data}/>
       <h1>{data.title}</h1>
       <div className="dt-meta">{status}<Glyph name={data.visibility==="public"?"globe":"lock"}/>{data.visibility==="public"?"公开课":"私有课"}</div>
       <small>{label} · {audience}</small>
     </div>
     {["教学管理","课程设置"].map((group,i)=><div className="dt-nav-group" key={group}>
       <small>{group}</small>
       {links.slice(i?4:0,i?undefined:4).map(([key,title,icon])=>
         <button type="button" className="quiet" key={key} aria-current={section===key||(key==="review"&&section==="history")?"page":undefined} onClick={()=>go(key)}>
           <Glyph name={icon}/>{title}
         </button>)}
     </div>)}
   </nav>
 }
 function closeChapter(){
   if(!mutating&&canLeaveEditor())setChapter(undefined);
 }
 async function writeChapter(value:Partial<Chapter>){
   if(waiting.current||archived)return;
   const changed=value.id&&chapters.find(c=>c.id===value.id)?.is_visible!==value.is_visible;
   const ids=new Set(lessons.filter(l=>l.chapter_id===value.id&&l.is_visible).map(l=>l.id));
   const affected=exercises.filter(q=>ids.has(q.lesson_id)&&q.is_visible&&q.purpose==="graded");
   const delta=affected.reduce((sum,q)=>sum+(q.max_score??0),0);
   if(changed&&affected.length&&!confirm("涉及 "+affected.length+" 道计分作业，课程满分将"+
     (value.is_visible?"增加":"减少")+delta+" 分。"+(value.is_visible?"按已有最高有效分恢复计分。":"历史成绩保留。")+"继续？"))return;
   waiting.current=true;setMutating(true);setError("");
   try{
     const result=await api<{id:number}>("/courses/"+data.id+"/chapters"+(value.id?"/"+value.id:""),value.id?"PUT":"POST",{
       title:value.title?.trim(),is_visible:value.is_visible,sort_order:value.sort_order,is_free_preview:!!value.is_free_preview,course_revision:data.revision});
     const id=result.id;setReasonText("");
     update({...state,expanded:value.id?expanded:Array.from(new Set([...expanded,id])),focus:value.id?"chapter-"+id:"append-"+id});
     setChapter(undefined);refresh("章节已保存。")
   }catch(err){setError(explain(err))}finally{waiting.current=false;setMutating(false)}
 }
 const warning=error&&<p role="alert">{error} <button type="button" className="quiet" onClick={()=>{if(leave()){setChapter(undefined);setError("");refresh()}}}>刷新课程</button></p>;
 function openPreview(){
   if(!leave())return;
   if(!focused){props.preview(active?.id);return}
   const visible=lessons.filter(l=>(l.chapter_id??0)===focused.id&&l.is_visible);
   const reason=!learning?"尚未开课，学生无法进入本章。":!focused.is_visible?"本章已隐藏，学生暂不可见。":!visible.length?"本章暂无学生可见的课时。":"";
   setReasonText(reason);
   if(!reason)props.preview(visible.find(l=>l.id===active?.id)?.id??visible[0].id,focused.id)
 }
 const header=<div className="dt-row dt-title">
   <div><h2>{focused?.title??"课程内容"}</h2>{!focused&&<p>{chapters.length} 个章节　·　{lessons.length} 个课时　·　{exercises.length} 道习题</p>}</div>
   <div className="dt-actions">
     <button className="quiet dt-outline" disabled={busy} onClick={openPreview}><Glyph name="eye"/>{focused?"预览本章（学生视角）":"查看学生视图"}</button>
     {!archived&&teacher&&<button className="quiet dt-outline" disabled={busy} onClick={()=>{if(leave())props.access()}}><Glyph name={learning?"pause":"play"}/>{learning?"关闭学习入口":"开始授课"}</button>}
   </div>
 </div>;
 const addChapter=<button className="dt-new-chapter" disabled={busy} onClick={()=>{if(leave()){setError("");setChapter({})}}}><Glyph name="add"/>添加章节</button>;
 const addLesson=<button className="quiet dt-outline" disabled={busy} onClick={()=>start()}><Glyph name="add"/>直接新增课时</button>;
 function lessonRow(l:Lesson,ch:Chapter,number:number){
   const open=state.active===l.id,kind=l.content_type??"markdown";
   const readable=l.is_visible&&ch.is_visible&&learning;
   const trial=readable&&data.visibility==="public"&&!archived&&l.asset_visible&&(ch.is_free_preview||l.is_free_preview);
   const reason=!ch.is_visible?"章节「"+ch.title+"」已隐藏":!l.is_visible?"课时已隐藏":!learning?"开课后可见":"学生可见";
   return <div key={l.id} className="dt-item">
     <div className="dt-lesson">
       <button className="quiet dt-summary" id={"lesson-"+l.id} aria-label={l.title} aria-expanded={open} onClick={()=>{
         if(!leave())return;
         props.select(l.id);update({...state,active:open?undefined:l.id})
       }}>
         <span className="dt-index" aria-hidden="true">{number}</span>
         <span className={"dt-file "+kind}><Glyph name={kind.startsWith("slide")?"slides":"doc"}/></span>
         <span><strong>{l.title}</strong><small>{formats[kind]}　·　{exercises.filter(q=>q.lesson_id===l.id).length} 道习题{trial?"　·　游客可试看":""}</small></span>
         <Glyph name={open?"down":"right"}/>
       </button>
       <span className={"dt-visibility"+(readable?" on":"")}>{readable?<i/>:<Glyph name="hide"/>}{reason}</span>
       <button type="button" className="quiet dt-read" title={l.title} onClick={()=>props.inspect(l.id)}><Glyph name="eye"/>预览</button>
       {!archived&&<button className="quiet dt-edit" title={l.title} aria-label={lessons.length>1?"编辑课时 "+l.title:"编辑课时"} onClick={()=>start(l)}><Glyph name="edit"/>编辑课时</button>}
       <button type="button" className="quiet dt-more" aria-label={l.title+"的更多操作"} onClick={()=>setMenu(l)}><Glyph name="dots"/></button>
     </div>
     {open&&<div className="dt-detail">{props.renderBody(l,false)}</div>}
   </div>
 }
 function chapterBlock(c:Chapter,index:number){
   const open=!!focused||expanded.includes(c.id),items=lessons.filter(l=>(l.chapter_id??0)===c.id);
   const ids=new Set(items.map(l=>l.id));
   const tasks=exercises.filter(q=>ids.has(q.lesson_id));
   const visible=learning&&c.is_visible?items.filter(l=>l.is_visible).length:0;
   const points=tasks.filter(q=>q.effective_visible&&q.purpose==="graded").reduce((sum,q)=>sum+(q.max_score??0),0);
   return <section className="dt-chapter" key={c.id}>
     <div className="dt-chapter-head">
       <h3><button className="quiet" id={"chapter-"+c.id} aria-expanded={open} disabled={!!focused} onClick={()=>{
         if(open&&items.some(l=>l.id===state.active)&&!leave())return;
         update({...state,expanded:open?expanded.filter(id=>id!==c.id):[...expanded,c.id]})
       }}>
         {!focused&&<Glyph name={open?"down":"right"}/>}<span className="dt-number">{c.id?String(index+(groups[0].id?1:0)).padStart(2,"0"):"—"}</span>
         {focused?"本章内容":c.title}
       </button></h3>
       <small className="dt-tally">{visible}/{items.length} 课时可见 · {tasks.length} 题{focused?" · 计分满分 "+points+" 分":""}</small>
       {!focused&&!!c.id&&<button className="quiet dt-zoom" aria-label={"只看本章 "+c.title} onClick={()=>{
         if(leave()){setReasonText("");update({...state,focusedChapter:c.id,focus:"desk-start"})}
       }}>只看本章</button>}
       {!!c.id&&(!archived?<><button role="switch" className="quiet dt-switch" aria-checked={c.is_visible} aria-label={c.title+"章节可见"} disabled={busy}
         onClick={()=>{if(leave())void writeChapter({...c,is_visible:!c.is_visible})}}><i/>{c.is_visible?"可见":"隐藏"}</button>
         <button className="quiet dt-icon" aria-label={"编辑章节 "+c.title} disabled={busy} onClick={()=>{if(leave()){setError("");setChapter(c)}}}><Glyph name="edit"/></button></>:
         <span>{c.is_visible?"可见":"已隐藏"}</span>)}
     </div>
     {open&&<>
       {items.map((l,n)=>lessonRow(l,c,n+1))}
       {!archived&&!!c.id?<div className="dt-append"><button id={"append-"+c.id} className="quiet" onClick={()=>start(undefined,c.id)}><Glyph name="add"/>在本章新增课时</button></div>
        :!items.length&&<p className="dt-append">暂无课时</p>}
     </>}
   </section>
 }
 function outline(){
   return <>
     {focused&&<button className="quiet dt-back" onClick={()=>{
       if(!leave())return;
       setReasonText("");update({...state,focusedChapter:undefined,expanded:Array.from(new Set([...expanded,focused.id])),focus:"chapter-"+focused.id})
     }}><Glyph name="back"/>返回全部章节</button>}
     {header}
     {focused&&reasonText&&<p className="dt-note" role="status">{reasonText}</p>}
     {!archived&&!learning&&!empty&&<p className="dt-note">尚未开课。开始授课不会自动显示隐藏内容。</p>}
     {empty?<div className="dt-empty">
       <div><Glyph name="book"/></div>
       <h3>{archived?"暂无课程内容":"从第一章开始"}</h3>
       {!archived&&<><p>先添加章节来组织内容。直接新增课时会在保存时创建隐藏的默认章节。</p>
         <div className="dt-actions">{addChapter}{addLesson}</div></>}
     </div>:focused?chapterBlock(focused,groups.indexOf(focused)):<>
       <div className="dt-row dt-toolbar">
         <button className="quiet" onClick={()=>{if(!allOpen||leave())update({...state,expanded:allOpen?[]:groups.map(g=>g.id)})}}>
           <Glyph name={allOpen?"fold":"unfold"}/>{allOpen?"全部收起":"全部展开"}
         </button>
         {!archived&&<div className="dt-actions">{addChapter}{!chapters.length&&addLesson}</div>}
       </div>
       {groups.map(chapterBlock)}
     </>}
   </>
 }
 function panel(){
   if(editing){
     if(editing.id&&!edited)return <p role="alert">课时已变更。<button onClick={()=>finish()}>返回课程内容</button></p>;
     return <>
       <button type="button" aria-label="返回课程内容" className="quiet dt-back" onClick={()=>{if(leave())finish()}}><Glyph name="back"/>课程内容</button>
       {props.renderEditor(edited,editing.chapter,finish)}
       {edited&&<section className="dt-detail dt-exercises"><h3>习题管理与试答</h3>{props.renderBody(edited,true)}</section>}
     </>
   }
   if(section==="content")return outline();
   if(section==="grades")return <Grades course={data.id} staff plan={archived?undefined:{detail:data,teacher,refresh}}/>;
   if(section==="rules")return <section className="panel dt-rules"><h2>计分规则</h2>
     {!teacher&&<p>助教可以调整练习满分，计分作业由本课教师或平台管理员调整。</p>}
     {!exercises.length&&<p>课程中还没有习题。</p>}
     {!archived&&<GradingPlan detail={data} teacher={teacher} refresh={refresh}/>}
     {exercises.map(q=><div className="dt-row" key={q.id}><span>{q.title}</span><small>{q.purpose==="graded"?(q.effective_visible?"计分作业":"计分作业 · 已隐藏，暂不计分"):"练习"} · {q.max_score} 分</small></div>)}
   </section>;
   if(section==="history"||section==="review")return <>
     <div className="dt-actions dt-tabs">
       <button aria-pressed={section==="review"} className="quiet" onClick={()=>go("review")}>全班编程审阅</button>
       <button aria-pressed={section==="history"} className="quiet" onClick={()=>go("history")}>我的试答记录</button>
     </div>
     {section==="history"?<><p>仅本人选择题和编程题试答，不计入学生成绩。</p><MySubmissions course={data.id}/></>:<Review course={data}/>}
   </>;
   return <ManageCourse key={section} section={section} course={data} manageMembers={teacher} back={back} refresh={refresh} notice={notice}/>;
 }
 return <div className="dt-layout">
   <aside className="dt-side">{navigation()}</aside>
   <div className="dt-pane" aria-busy={busy} ref={pane} id="desk-start" tabIndex={-1}>
     <div className="dt-mobile"><button className="quiet" onClick={()=>setDrawer(true)} aria-haspopup="dialog"><Glyph name="menu"/>教学管理</button>{status}</div>
     {archived&&<p className="dt-note">课程已归档，内容仅供查看。已停止招生和提交。</p>}
     {notice&&!busy&&section==="content"&&<p role="status" className="dt-note">{notice}</p>}
     {!chapter&&warning}
     {panel()}
   </div>
   {drawer&&<Dialog drawer title="教学工作台" close={()=>setDrawer(false)}>{navigation()}</Dialog>}
   {chapter&&<Dialog title={chapter.id?"编辑章节":"添加章节"} close={closeChapter}>
     <form aria-label="章节设置" method="post" onSubmit={e=>{
       e.preventDefault();const f=new FormData(e.currentTarget);
       void writeChapter({id:chapter.id,title:String(f.get("title")),sort_order:Number(f.get("order")),is_visible:f.has("visible"),is_free_preview:f.has("preview")})
     }}>
       <label>章节名称<input required name="title" maxLength={160} defaultValue={chapter.title}/></label>
       <label>排序号<input required type="number" name="order" defaultValue={chapter.sort_order??Math.max(0,...chapters.map(c=>c.sort_order??0))+10}/></label>
       <label><input name="visible" type="checkbox" defaultChecked={chapter.is_visible}/> 章节可见</label>
       <label><input name="preview" type="checkbox" defaultChecked={chapter.is_free_preview}/> 允许整章试看</label>
       <small>仅公开且已开课的可见课件可供游客试看。隐藏章节会保留课时原有的可见设置。</small>
       {warning}
       <button disabled={busy}>保存章节</button>
     </form>
   </Dialog>}
   {menu&&<Dialog title={menu.title} close={()=>setMenu(undefined)}>
     <button className="quiet" onClick={()=>{setMenu(undefined);props.inspect(menu.id)}}>预览课时</button>
     {!archived&&<button className="quiet" onClick={()=>{setMenu(undefined);start(menu)}}>编辑课时</button>}
     <button className="quiet" onClick={()=>{setMenu(undefined);if(leave()){props.select(menu.id);update({...state,active:menu.id,focus:"lesson-"+menu.id})}}}>查看课件与习题</button>
   </Dialog>}
 </div>
}
