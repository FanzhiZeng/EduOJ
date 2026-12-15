import { useEffect, useRef, useState } from "react";
import type { Detail } from "./api";

type Lesson = Detail["lessons"][number];
export type View = "lessons" | "grades" | "review" | "manage" | "history";
export function orderedLessons(data: Detail) {
  const order = new Map(data.chapters?.map((c,i)=>[c.id,i]));
  const pos = (lesson:Lesson) => order.get(lesson.chapter_id ?? -1) ?? -1;
  return data.lessons.slice().sort((a,b)=>
    pos(a)-pos(b) || (a.sort_order??0)-(b.sort_order??0) || a.id-b.id);
}

type Group={id:number;title:string;lessons:Lesson[]};

// Group only the authorized lessons, never infer which hidden chapters exist.
export function readingGroups(data:Detail,lessons:Lesson[]):Group[]{
 const groups=new Map<number,Group>();
 const names=new Map(data.chapters?.map(c=>[c.id,c.title]));
 for(const item of lessons){
   const id=item.chapter_id??0;
   let group=groups.get(id);
   if(!group){
     group={id,title:names.get(id)??"未分章",lessons:[]};
     groups.set(id,group);
   }
   group.lessons.push(item);
 }
 return [...groups.values()];
}

export function chapterName(title:string,index:number){
 return index<0||/^\s*(?:第\s*[0-9一二三四五六七八九十百零〇两]+\s*章|(?:chapter|unit)\s*\d+)/i.test(title)?title:"第 "+(index+1)+" 章　"+title;
}

export function ChapterPath({data,lessons,lesson}:{
 data:Detail;lessons:Lesson[];lesson:Lesson;
}){
 const groups=readingGroups(data,data.role==='student'?orderedLessons(data):lessons).filter(g=>g.id!==0);
 const index=groups.findIndex(g=>g.id===lesson.chapter_id);
 if(index<0)return null;
 return <div className="chapter-path"><strong>{chapterName(groups[index].title,index)}</strong></div>;
}

export function canLeaveEditor(scope: ParentNode = document) {
  const selector = scope===document ? ".workspace form[data-edited]" : "form[data-edited]";
  return !scope.querySelector(selector) ||
    window.confirm("还有未保存的修改。放弃修改并离开？");
}

type Props = {
  data: Detail;
  lessons: Lesson[];
  current?: Lesson;
  view: View;
  staff: boolean;
  preview: boolean;
  choose: (view:View, lesson?:number)=>void;
};

export function CourseOutline({data,lessons,current,view,staff,preview,choose}:Props) {
  const drawer = useRef<HTMLDialogElement>(null);
  const [mobile,setMobile] = useState(()=>window.matchMedia?.("(max-width: 52rem)").matches ?? false);
  useEffect(()=>{
    const query=window.matchMedia?.("(max-width: 52rem)");
    if (!query) return;
    const resize=()=>setMobile(query.matches);
    query.addEventListener("change",resize);
    return ()=>query.removeEventListener("change",resize);
  },[]);

  function go(next: View, id?:number) {
    const same = next===view && (id===undefined || id===current?.id);
    if (!same && !canLeaveEditor()) return;
    drawer.current?.close();
    choose(next,id);
  }
  const groups=readingGroups(data,lessons);
  // Keep the chapter number from the complete student directory in a scoped preview.
  const numbers=new Map(readingGroups(data,orderedLessons(data)).filter(g=>g.id!==0).map((g,i)=>[g.id,i]));
  const numberedGroups=groups.filter(g=>g.id!==0);
  const [collapsed,setCollapsed]=useState<number[]>(()=>numberedGroups.filter(g=>g.id!==current?.chapter_id).map(g=>g.id));
  useEffect(()=>{
    const id=current?.chapter_id??0;
    if(view==="lessons")setCollapsed(list=>list.includes(id)?list.filter(n=>n!==id):list);
  },[current?.id,current?.chapter_id,view]);
  const link = (target:View, title:string) =>
    <button type="button" aria-pressed={view===target} onClick={()=>go(target)}>{title}</button>;
  const nav = <nav className="course-outline" aria-label="课程目录">
    <div className="outline-list">
      {groups.map(group=>{
        const here=group.id===(current?.chapter_id??0);
        const folded=group.id!==0&&collapsed.includes(group.id);
        const numbered=numbers.get(group.id)??-1;
        const name=chapterName(group.title,numbered);
        return <div key={group.id} className={"reader-group"+(here?" current-group":"")}>
          {group.id!==0&&<button className="group-toggle" type="button" aria-expanded={!folded}
           onClick={()=>setCollapsed(list=>folded?list.filter(id=>id!==group.id):[...list,group.id])}>
            <strong>{name}</strong><small>{group.lessons.length} 课时</small>
            <svg width="15" height="15" aria-hidden="true" viewBox="0 0 16 16"><path d={folded?"M6 4l4 4-4 4":"M4 6l4 4 4-4"} stroke="currentColor" strokeWidth="1.7" fill="none"/></svg>
          </button>}
          <div hidden={folded}>
          {group.lessons.map((lesson,i)=><button key={lesson.id} type="button" data-lesson-id={lesson.id}
             aria-current={view==="lessons"&&current?.id===lesson.id?"step":undefined}
             onClick={()=>go("lessons",lesson.id)}>
             <span aria-hidden="true">{i+1}</span><span>{lesson.title}</span>
          </button>)}
          </div>
        </div>;
      })}
    </div>
    {!preview && (staff || data.role!=="guest") && <div className="outline-actions">
      {(!lessons.length || view!=="lessons") && link("lessons","课程内容")}
      {link("history","我的提交")}
      {link("grades","成绩簿")}
      {staff && link("review","提交审阅")}
      {staff && link("manage","选课与成员")}
    </div>}
  </nav>;
  if (!mobile) return <aside className="outline-rail">{nav}</aside>;
  return <div className="outline-mobile">
    <button type="button" className="quiet" aria-haspopup="dialog" onClick={()=>{
      setCollapsed(ids=>ids.filter(id=>id!==current?.chapter_id));
      drawer.current?.showModal();
      requestAnimationFrame(()=>drawer.current?.querySelector<HTMLElement>('[aria-current="step"]')?.scrollIntoView?.({block:"nearest"}));
    }}>
      <svg aria-hidden="true" width="20" height="20" viewBox="0 0 24 24">
        <path d="M3 6h18M3 12h18M3 18h18" stroke="currentColor" strokeWidth="1.8"/>
      </svg>目录
    </button>
    <dialog className="outline-drawer" ref={drawer} aria-label="课程目录"
      onClick={e=>{if(e.target===e.currentTarget) e.currentTarget.close();}}>
      <div className="drawer-inner">
        <div className="drawer-caption">课程目录<button aria-label="关闭目录" className="quiet"
          onClick={()=>drawer.current?.close()}>×</button></div>
        {nav}
      </div>
    </dialog>
  </div>;
}

export function LessonSteps({lessons,index,onNavigate}:{
  lessons: Lesson[]; index:number; onNavigate:(lesson:number)=>void;
}) {
  if (index<0 || index>=lessons.length) return null;
  const current=lessons[index];
  const siblings=lessons.filter(l=>(l.chapter_id??0)===(current.chapter_id??0));
  const position=siblings.indexOf(current);
  const previous=siblings[position-1],next=siblings[position+1];
  return <nav className="lesson-steps" aria-label="切换课时">
    <button type="button" className="quiet" disabled={!previous} title={previous?.title}
      onClick={()=>previous&&onNavigate(previous.id)}><span aria-hidden="true">← </span>上一课时</button>
    <span aria-live="polite" aria-atomic="true">{position+1} / {siblings.length}</span>
    <button type="button" disabled={!next} title={next?.title}
      onClick={()=>next&&onNavigate(next.id)}>下一课时<span aria-hidden="true"> →</span></button>
  </nav>;
}
