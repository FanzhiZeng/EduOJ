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
  const names = new Map(data.chapters?.map(c=>[c.id,c.title]));
  const link = (target:View, title:string) =>
    <button type="button" aria-pressed={view===target} onClick={()=>go(target)}>{title}</button>;
  const nav = <nav className="course-outline" aria-label="课程目录">
    <div className="outline-list">
      {lessons.map((lesson,i)=>{
        const chapter = names.get(lesson.chapter_id ?? -1);
        const active = view==="lessons" && current?.id===lesson.id;
        return <div key={lesson.id}>
          {chapter && lessons[i-1]?.chapter_id!==lesson.chapter_id && <strong>{chapter}</strong>}
          <button type="button" data-lesson-id={lesson.id} aria-current={active?"step":undefined}
            onClick={()=>go("lessons",lesson.id)}>
            <span aria-hidden="true">{i+1}</span><span>{lesson.title}</span>
          </button>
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
    <button type="button" className="quiet" aria-haspopup="dialog" onClick={()=>drawer.current?.showModal()}>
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
  const previous=lessons[index-1],next=lessons[index+1];
  return <nav className="lesson-steps" aria-label="切换课时">
    <button type="button" className="quiet" disabled={!previous} title={previous?.title}
      onClick={()=>previous&&onNavigate(previous.id)}><span aria-hidden="true">← </span>上一课时</button>
    <span aria-live="polite" aria-atomic="true">{index+1} / {lessons.length}</span>
    <button type="button" disabled={!next} title={next?.title}
      onClick={()=>next&&onNavigate(next.id)}>下一课时<span aria-hidden="true"> →</span></button>
  </nav>;
}
