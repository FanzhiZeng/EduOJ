import { useEffect, useRef, useState } from "react";
import Markdown from "react-markdown";
import Reveal from "reveal.js";
import "reveal.js/reveal.css";

export default function Slides({text}:{text:string}){
  const ref=useRef<HTMLDivElement>(null),deck=useRef<InstanceType<typeof Reveal>|null>(null);
  const pages=text.split(/^---\s*$/m);const [index,setIndex]=useState(0);
  useEffect(()=>{
    if(!ref.current)return;
    const instance=new Reveal(ref.current,{embedded:true,keyboardCondition:"focused",hash:false,controls:false,progress:true,transition:"none",disableLayout:false});
    let live=true;
    instance.on("slidechanged",()=>{if(live)setIndex(instance.getIndices().h)});
    void instance.initialize().then(()=>{if(live)deck.current=instance;else instance.destroy();});
    return()=>{live=false;if(deck.current===instance){instance.destroy();deck.current=null;}};
  },[text]);
  return <div className="reader"><div className="reader-tools"><button disabled={index===0} onClick={()=>deck.current?.prev()}>上一页</button>
    <span>{index+1} / {pages.length}</span><button disabled={index>=pages.length-1} onClick={()=>deck.current?.next()}>下一页</button>
    <button onClick={()=>ref.current?.requestFullscreen().catch(()=>{})}>全屏</button></div>
    <div className="reveal" ref={ref} tabIndex={0}><div className="slides">{pages.map((md,i)=><section key={i}><Markdown skipHtml>{md}</Markdown></section>)}</div></div></div>;
}
