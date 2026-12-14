import {useLayoutEffect,useRef} from "react";
import {basicSetup} from "codemirror";
import {cpp} from "@codemirror/lang-cpp";
import {EditorView} from "@codemirror/view";
import {darkEditor,codeColors} from "./codeTheme";

export default function CheckerEditor({value,onChange}:{value:string;onChange:(code:string)=>void}){
  const host=useRef<HTMLDivElement>(null);
  const view=useRef<EditorView|null>(null);
  const change=useRef(onChange);
  useLayoutEffect(()=>{change.current=onChange});
  useLayoutEffect(()=>{
    const editor=new EditorView({parent:host.current!,doc:value,extensions:[
      basicSetup,cpp(),darkEditor,codeColors,EditorView.lineWrapping,
      EditorView.contentAttributes.of({"aria-label":"Checker 源码","aria-multiline":"true",spellcheck:"false"}),
      EditorView.updateListener.of(u=>{if(u.docChanged)change.current(u.state.doc.toString())})
    ]});
    view.current=editor;
    return ()=>{view.current=null;editor.destroy()};
  },[]);
  useLayoutEffect(()=>{
    const editor=view.current;
    if(editor && editor.state.doc.toString()!==value){
      editor.dispatch({changes:{from:0,to:editor.state.doc.length,insert:value}});
    }
  },[value]);
  return <div className="checker-editor" ref={host}/>;
}
