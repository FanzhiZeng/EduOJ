import { useEffect, useRef, useState, type FormEvent } from "react";
import { basicSetup } from "codemirror";
import { EditorState } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { cpp } from "@codemirror/lang-cpp";
import { syntaxHighlighting, HighlightStyle } from "@codemirror/language";
import { tags } from "@lezer/highlight";
import { python } from "@codemirror/lang-python";
import { api, ApiError, explain, type Detail, type Language } from "./api";

const darkEditor = EditorView.theme({
  "&": {backgroundColor:"#172338",color:"#e3eeff",borderRadius:"12px",overflow:"hidden"},
  ".cm-scroller": {minHeight:"220px",maxHeight:"60vh",fontFamily:"Consolas,monospace",lineHeight:"1.65"},
  ".cm-content": {caretColor:"white",paddingBlock:"14px"},
  ".cm-gutters": {backgroundColor:"#172338",color:"#9aafcd",border:"0",paddingInline:"6px"},
  ".cm-activeLine, .cm-activeLineGutter": {backgroundColor:"#22324c"},
  ".cm-cursor": {borderLeftColor:"white"},
  "&.cm-focused .cm-selectionBackground, .cm-selectionBackground": {backgroundColor:"#345482"},
  "&.cm-focused": {outline:"3px solid #4079f7",outlineOffset:"2px"}
}, {dark:true});
const codeColors = syntaxHighlighting(HighlightStyle.define([
  {tag:[tags.keyword,tags.typeName],color:"#c2b1ff"},
  {tag:[tags.number,tags.bool],color:"#ffcb86"},
  {tag:tags.string,color:"#93ebd4"},
  {tag:tags.comment,color:"#adc0da",fontStyle:"italic"},
  {tag:tags.function(tags.variableName),color:"#92d3ff"}
]));

type Exercise=Detail["exercises"][number];
const labels:Record<Language,string>={python3:"Python 3",c:"C17",cpp:"C++17"};
const defaults:Record<Language,string>={
  python3:"# 在这里读取输入并输出结果\n",
  c:"#include <stdio.h>\n\nint main(void) {\n    /* 在这里完成题目 */\n    return 0;\n}\n",
  cpp:"#include <iostream>\n\nint main() {\n    // 在这里完成题目\n    return 0;\n}\n"
};
function TemplateSettings({exercise,refresh}:{exercise:Exercise;refresh:()=>void}){
  const [enabled,setEnabled]=useState<Language[]>(exercise.languages??["python3"]);
  const [lang,setLang]=useState<Language>("python3");
  const [codes,setCodes]=useState({...defaults,...exercise.starter_codes});
  const [error,setError]=useState(""),[busy,setBusy]=useState(false);
  async function save(e:FormEvent<HTMLFormElement>){
    const form=e.currentTarget;
    e.preventDefault();setBusy(true);setError("");
    try{await api("/exercises/"+exercise.id+"/templates","PUT",{template_version:exercise.template_version,languages:enabled,starter_codes:codes});delete form.dataset.edited;refresh()}
    catch(err){setError(explain(err))}finally{setBusy(false)}
  }
  return <details><summary>设置语言与起始代码</summary><form onSubmit={save}>
    <fieldset disabled={busy}><legend>允许提交的语言</legend>{(Object.keys(labels) as Language[]).map(k=><label key={k}><input type="checkbox" checked={enabled.includes(k)} onChange={()=>setEnabled(enabled.includes(k)?enabled.filter(v=>v!==k):[...enabled,k])}/>{labels[k]}</label>)}</fieldset>
    <label>模板语言<select disabled={busy} value={lang} onChange={e=>setLang(e.target.value as Language)}>{(Object.keys(labels) as Language[]).map(k=><option key={k} value={k}>{labels[k]}</option>)}</select></label>
    <label>起始代码<textarea disabled={busy} value={codes[lang]} onChange={e=>setCodes({...codes,[lang]:e.target.value})} rows={7}/></label>
    {error&&<p role="alert">{error}</p>}<button disabled={busy||!enabled.length}>保存语言与模板</button>
  </form></details>
}
function Draft({exercise,lang,user,onSent,refresh,trial}:{trial:boolean;refresh:()=>void;exercise:Exercise;lang:Language;user:number;onSent:(id:number)=>void}){
  const storageKey="eduoj:draft:"+user+":"+exercise.id+":"+lang;
  const template=exercise.starter_codes?.[lang]??defaults[lang];
  const host=useRef<HTMLDivElement>(null),editor=useRef<EditorView|null>(null);
  const [busy,setBusy]=useState(false),[error,setError]=useState("");
  const [conflict,setConflict]=useState(false);
  useEffect(()=>{
    if(!host.current)return;
    let doc=template;
    try{doc=localStorage.getItem(storageKey)??template}catch{ /* Storage can be unavailable in private browsing. */ }
    const view=new EditorView({parent:host.current,state:EditorState.create({doc,extensions:[
      basicSetup,darkEditor,codeColors,lang==="python3"?python():cpp(),EditorView.lineWrapping,
      EditorView.contentAttributes.of({"aria-label":labels[lang]+" 代码"}),
      EditorView.updateListener.of(update=>{if(update.docChanged){try{localStorage.setItem(storageKey,update.state.doc.toString())}catch{/* The current editor still holds the draft. */}}})
    ]})});
    editor.current=view;return ()=>{view.destroy();editor.current=null};
  },[storageKey,lang,template]);
  async function submit(e:FormEvent){
    e.preventDefault();const source=editor.current?.state.doc.toString();
    if(!source?.trim()){setError("请输入代码");return}
    setBusy(true);setError("");
    try{const r=await api<{submission_id:number}>("/exercises/"+exercise.id+"/submissions","POST",{language:lang,source_code:source,template_version:exercise.template_version});onSent(r.submission_id)}
    catch(err){setConflict(err instanceof ApiError && err.status===409);setError(explain(err))}finally{setBusy(false)}
  }
  function reset(){const view=editor.current;if(!view || !window.confirm("用当前起始代码替换这份草稿？"))return;
    view.dispatch({changes:{from:0,to:view.state.doc.length,insert:template}});
    try{localStorage.removeItem(storageKey)}catch{/* No persistent storage. */}
  }
  return <form className="code-answer" onSubmit={submit}><div ref={host} className="program-editor"/><div><button disabled={busy}>{trial?"试答判题":"提交判题"}</button> <button className="quiet" type="button" onClick={reset}>重置为默认模板</button></div>{error&&<p role="alert">{error} {conflict&&<button type="button" onClick={refresh}>刷新题目</button>}</p>}</form>
}
export function Programming({exercise,user,canEdit,archived,refresh,onSent,language,onLanguage}:{
  language?:Language;onLanguage?:(lang:Language)=>void;exercise:Exercise;user:number;canEdit:boolean;archived:boolean;refresh:()=>void;onSent:(id:number)=>void}){
  const languages=exercise.languages??["python3"];
  const [preferred,setPreferred]=useState<Language>(language??"python3");
  const lang=languages.includes(preferred)?preferred:languages[0];
  return <>{canEdit && !exercise.source_id && <TemplateSettings key={exercise.template_version} exercise={exercise} refresh={refresh}/>}
    {!archived && <><label>提交语言<select value={lang} onChange={e=>{const value=e.target.value as Language;setPreferred(value);onLanguage?.(value)}}>{languages.map(k=><option value={k} key={k}>{labels[k]}</option>)}</select></label>
    <Draft trial={canEdit} key={user+":"+exercise.id+":"+lang+":"+exercise.template_version} refresh={refresh} exercise={exercise} lang={lang} user={user} onSent={onSent}/></>}
  </>;
}
