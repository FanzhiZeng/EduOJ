import {useState} from "react";
import Markdown from "react-markdown";
import remarkMath from "remark-math";
import rehypeKatex from "rehype-katex";
import "katex/dist/katex.min.css";

function Example({name,value}:{name:string;value:string}){
  const [notice,setNotice]=useState("");
  async function copy(){
    try{await navigator.clipboard.writeText(value);setNotice("已复制")}
    catch{setNotice("请手动复制")}
  }
  return <div className="example-part"><div><strong>{name}</strong>
    <button type="button" className="quiet" onClick={copy} aria-label={"复制"+name}>{notice||"复制"}</button></div>
    <pre>{value}</pre></div>;
}

export function Statement({text,samples}:{text:string;samples:{input:string;output:string}[]}){
  return <div className="problem-text">
    <Markdown skipHtml remarkPlugins={[remarkMath]} rehypePlugins={[rehypeKatex]}>{text}</Markdown>
    {samples.map((s,i)=><div className="samples" key={i+":"+s.input+":"+s.output}>
      <Example name={"样例输入"+(samples.length>1?" "+(i+1):"")} value={s.input}/>
      <Example name={"样例输出"+(samples.length>1?" "+(i+1):"")} value={s.output}/>
    </div>)}
  </div>;
}
