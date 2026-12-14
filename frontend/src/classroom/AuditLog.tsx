import {useState, type FormEvent} from "react";
import {useLoad} from "./useLoad";
import {Pages} from "./Pages";
import "./audit.css";

const groups:Record<string,string>={
  auth:"登录与注册",account:"账号管理",course:"课程与成员",teaching:"教学内容",assessment:"判题与成绩"
};
const actions:Record<string,string>={
  "bank.grant":"授权引用题目","bank.revoke":"撤销题目授权",
  "auth.login":"登录","auth.rejected":"登录","auth.logout":"退出登录","auth.register":"注册账号",
  "account.enable":"启用账号","account.disable":"停用账号","account.password":"修改本人密码",
  "account.profile":"修改显示名称","account.reset":"重置用户密码","account.recover":"恢复管理员密码",
  "course.create":"创建课程","course.settings":"修改课程设置","course.join":"加入课程",
  "course.open":"开放学习","course.close":"关闭学习","course.learning_access":"调整学习入口",
  "course.archive":"归档课程","course.restore":"解除归档","course.delete":"删除课程",
  "member.change":"调整课程成员","content.visibility":"调整内容与可见性","exercise.grading":"调整计分规则",
  "chapter.create":"创建章节","lesson.create":"创建课时","lesson.edit":"修改课时",
  "exercise.create":"创建习题","exercise.edit":"修改习题","exercise.templates":"修改编程模板",
  "asset.upload":"上传课件","testcase.show":"公开测试点","testcase.hide":"隐藏测试点",
  "testcase.import":"导入测试集","testcase.note":"保存测试点备注",
  "judge.rejudge":"发起重判","submission.review":"读取他人提交","grades.export":"生成成绩 CSV",
  "demo.v3.stage":"准备示范课程","demo.v3.publish":"更新示范课程","course.other":"课程变更"
};
const objects:Record<string,string>={user:"账号",course:"课程",asset:"课件",submission:"提交",
  chapter:"章节",lesson:"课时",exercise:"习题",testcase:"测试点"};
const sources:Record<string,string>={share:"引用授权",revoke:"撤销授权",platform:"平台事件",course:"课程审计",reset:"密码重置",asset:"课件上传",
  run:"重判任务",testcase:"测试点显隐"};
const roles:Record<string,string>={teacher:"教师",student:"学生",ta:"助教"};

type Entry={
  source:string;event_id:number;occurred_at:string;category:string;action:string;outcome:"failure"|"success";
  actor_id:number|null;actor:string|null;course_id:number|null;course:string|null;course_slug:string|null;
  target_type:string;target_id:number|null;target:string|null;revision:number|null;
  previous_role:string|null;new_role:string|null;
};
type Report={total:number;page:number;page_size:number;started_at:string;as_of:string;items:Entry[]};
const initial={q:"",group:"",result:"",from:"",to:""};
const date=new Intl.DateTimeFormat("zh-CN",{timeZone:"Asia/Shanghai",year:"numeric",month:"2-digit",day:"2-digit"});
const clock=new Intl.DateTimeFormat("zh-CN",{timeZone:"Asia/Shanghai",hour:"2-digit",minute:"2-digit",second:"2-digit",hourCycle:"h23"});

function EventRow({entry:e}:{entry:Entry}){
  const when=new Date(e.occurred_at);
  const actor=e.actor??(e.source==="reset"?"控制机恢复":"身份未验证");
  const object=e.target_id==null?"未匹配账号":(objects[e.target_type]??"对象")+" #"+e.target_id;
  const transition=e.action==="member.change"?
    (roles[e.previous_role??""]??"未加入")+" → "+(roles[e.new_role??""]??"已移除"):null;
  return <tr>
    <td><time dateTime={e.occurred_at}>{date.format(when)} <small>{clock.format(when)}</small></time></td>
    <td>{actor}</td>
    <th scope="row"><details>
      <summary>{actions[e.action]??"其他操作"}</summary>
      <div className="audit-details">
        <small>{sources[e.source]??"事件"} #{e.event_id}</small>
        {e.actor_id!=null&&<small>操作人 #{e.actor_id}</small>}
        {e.course_id!=null&&<small>课程 #{e.course_id} · {e.course_slug}</small>}
        {e.revision!=null&&<small>课程版本 {e.revision}</small>}
        {transition&&<small>{transition}</small>}
      </div>
    </details></th>
    <td>{e.target??e.course??object}
      {(e.target||e.course)&&<small>{object}</small>}
      {e.target&&e.course&&<small>{e.course}</small>}
    </td>
    <td><span className={"audit-outcome "+e.outcome}>{e.outcome==="failure"?"失败":"成功"}</span></td>
  </tr>;
}

export function AuditLog(){
  const [draft,setDraft]=useState(initial);
  const [query,setQuery]=useState({...initial,page:1,as_of:""});
  const [revision,reload]=useState(0);
  const [error,setError]=useState("");
  const params=new URLSearchParams({...query,page:String(query.page)});
  const result=useLoad<Report>("/admin/audit?"+params,revision);
  const data=result.data;
  function apply(next:typeof initial){
    if(next.from&&next.to&&next.to<next.from){
      setError("开始日期不能晚于结束日期。");return;
    }
    setError("");
    setQuery({...next,q:next.q.trim(),page:1,as_of:""});
    reload(n=>n+1);
  }
  function submit(e:FormEvent){e.preventDefault();apply(draft)}
  function clear(){setDraft(initial);apply(initial)}
  const dirty=(Object.keys(initial) as (keyof typeof initial)[]).some(k=>draft[k].trim()!==query[k]);
  return <section className="panel directory audit-log">
    <div className="dir-heading">
      <h2>操作审计</h2>
      <button type="button" className="quiet" onClick={()=>apply(draft)}>查看最新</button>
    </div>
    <form role="search" aria-label="筛选审计记录" onSubmit={submit}>
      <div className="audit-search">
        <input type="search" aria-label="搜索审计记录" placeholder="用户名、课程或对象编号"
          value={draft.q} onChange={e=>setDraft({...draft,q:e.target.value})}/>
        <select aria-label="操作类别" value={draft.group} onChange={e=>setDraft({...draft,group:e.target.value})}>
          <option value="">全部类别</option>
          {Object.entries(groups).map(([k,v])=><option key={k} value={k}>{v}</option>)}
        </select>
        <select aria-label="操作结果" value={draft.result} onChange={e=>setDraft({...draft,result:e.target.value})}>
          <option value="">全部结果</option><option value="success">成功</option><option value="failure">失败</option>
        </select>
      </div>
      <div className="audit-period">
        <label>开始日期<input type="date" value={draft.from} onChange={e=>setDraft({...draft,from:e.target.value})}/></label>
        <label>结束日期<input type="date" value={draft.to} onChange={e=>setDraft({...draft,to:e.target.value})}/></label>
        <button className="quiet" type="button" onClick={clear}>重置</button>
        <button type="submit">查询</button>
      </div>
      {error&&<p role="alert">{error}</p>}
    </form>
    {result.error?<p role="alert">审计记录读取失败。{result.error} <button className="quiet" onClick={()=>reload(n=>n+1)}>重试</button></p>:
      !data?<p role="status">正在读取审计记录…</p>:<>
      <div className="audit-total" role="status">
        <strong>共 {data.total} 条</strong>
        <small>{dirty?"条件已变更，请点击查询":"截至 "+date.format(new Date(data.as_of))+" "+clock.format(new Date(data.as_of))+"（北京时间）"}</small>
      </div>
      {data.items.length?<table aria-label="全局操作记录">
        <thead><tr><th scope="col">时间</th><th scope="col">操作人</th><th scope="col">操作</th>
          <th scope="col">对象</th><th scope="col">结果</th></tr></thead>
        <tbody>{data.items.map(e=><EventRow key={e.source+"-"+e.event_id} entry={e}/>)}</tbody>
      </table>:<p className="dir-empty">没有符合条件的记录。</p>}
      <Pages page={data.page} size={data.page_size} total={data.total}
        go={page=>setQuery({...query,page,as_of:data.as_of})}/>
      <details className="audit-help">
        <summary>记录范围与起始时间</summary>
        <p>平台审计表于 {date.format(new Date(data.started_at))} {clock.format(new Date(data.started_at))} 初始化。登录、资料、账号启停、成绩导出等从各节点升级后开始记录。</p>
        <p>此前已有的课程变更、课件上传、测试点显隐、密码重置和重判记录按原时间显示。失败记录仅覆盖登录凭据验证失败。未记录的操作无法追溯。</p>
        <p>时间和日期按北京时间显示。点击操作名称可核对来源和编号，课程名称按当前数据展示。</p>
      </details>
    </>}
  </section>;
}
