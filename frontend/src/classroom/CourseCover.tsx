import {useEffect,useRef,useState} from "react";
import {binary,type Course} from "./api";

function fallback(course:Course){
  return /python|编程|代码|程序设计|javascript|c\+\+/i.test([course.slug,course.title].join(" "))?"/terminal.svg":"/book.svg";
}

export function CourseCover({course,preview}:{course:Course;preview?:string}){
  const [image,setImage]=useState<{key:string;url:string}>();
  const key=course.has_cover&&preview===undefined?course.id+":"+course.revision:"";
  useEffect(()=>{
    if(!key)return;
    let url="";
    const controller=new AbortController();
    void binary("/courses/"+course.id+"/cover",{},controller.signal).then(async response=>{
      if(response.headers.get("content-type")!=="image/jpeg")return;
      const blob=await response.blob();
      if(controller.signal.aborted)return;
      url=URL.createObjectURL(blob);
      setImage({key,url});
    }).catch(()=>{if(!controller.signal.aborted)setImage(undefined)});
    return ()=>{controller.abort();if(url)URL.revokeObjectURL(url)};
  },[key,course.id]);
  const src=preview===undefined?(key&&image?.key===key?image.url:fallback(course)):
    preview?"data:image/jpeg;base64,"+preview:fallback(course);
  return <img src={src} alt="" width="500" height="226"/>;
}

// Crop the original locally. The API only accepts and re-encodes the small JPEG.
async function thumbnail(file:File){
  if(!["image/png","image/jpeg","image/webp"].includes(file.type)||!file.size||file.size>5*1024*1024)
    throw new Error("请选择不超过 5 MiB 的 PNG、JPEG 或 WebP 图片。");
  const header=new Uint8Array(await file.slice(0,12).arrayBuffer());
  const signature=Array.from(header,x=>x.toString(16).padStart(2,"0")).join("");
  if(!(signature.startsWith("ffd8ff")||signature.startsWith("89504e470d0a1a0a")||/^52494646.{8}57454250$/.test(signature)))
    throw new Error("文件内容与图片格式不符。");
  const bitmap=await createImageBitmap(file);
  try{
    const canvas=document.createElement("canvas");
    canvas.width=1000;canvas.height=452;
    const ctx=canvas.getContext("2d");
    if(!ctx)throw new Error("无法生成封面预览");
    ctx.fillStyle="white";ctx.fillRect(0,0,1000,452);
    const scale=Math.max(1000/bitmap.width,452/bitmap.height);
    const w=bitmap.width*scale,h=bitmap.height*scale;
    ctx.drawImage(bitmap,(1000-w)/2,(452-h)/2,w,h);
    for(const quality of [.9,.8,.65,.45]){
      const data=canvas.toDataURL("image/jpeg",quality).split(",")[1];
      if(data&&data.length<=430000)return data;
    }
    throw new Error("封面压缩后过大，请换一张图片。");
  }finally{bitmap.close()}
}

type Props={course:Course;value?:string;setValue:(value:string)=>void;loading:boolean;setLoading:(v:boolean)=>void};
export function CoverPicker({course,value,setValue,loading,setLoading}:Props){
  const input=useRef<HTMLInputElement>(null);
  const [error,setError]=useState("");
  async function choose(file?:File){
    if(!file)return;
    setError("");setLoading(true);
    try{setValue(await thumbnail(file))}
    catch(e){setError(e instanceof DOMException?"图片无法读取，请换一个文件。":e instanceof Error?e.message:"封面读取失败。")}
    finally{setLoading(false)}
  }
  return <div className="dt-cover">
    <h3>课程封面</h3>
    <div className="dt-cover-card">
      <CourseCover course={course} preview={value}/>
      <strong>{course.title.trim()||"未命名课程"}</strong>
    </div>
    <input ref={input} hidden accept="image/jpeg,image/png,image/webp" type="file" aria-label="选择课程封面"
      onChange={e=>{const file=e.currentTarget.files?.[0];e.currentTarget.value="";void choose(file)}}/>
    <div className="dt-actions">
      <button type="button" className="quiet dt-outline" disabled={loading} onClick={()=>input.current?.click()}>{loading?"读取中…":"上传封面"}</button>
      <button type="button" className="quiet" disabled={loading||value===""||(!course.has_cover&&!value)}
        onClick={()=>{setValue("");setError("")}}>恢复默认</button>
    </div>
    <small>PNG、JPEG 或 WebP，最大 5 MiB。居中裁剪，保存设置后生效。</small>
    {error&&<p role="alert">{error}</p>}
  </div>
}
