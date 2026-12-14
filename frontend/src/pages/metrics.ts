export const services = [
  {key:"api",title:"教学平台 API",description:"通过节点本机的 Nginx 请求健康检查接口，校验节点名称与服务响应。"},
  {key:"database",title:"教学数据库",description:"从应用节点检查 PostgreSQL 数据库连接。"},
  {key:"cache",title:"会话与缓存",description:"从应用节点向 Redis 发送 PING，确认服务可响应。"},
  {key:"sandbox",title:"判题沙箱",description:"检查本机 go-judge 端口能否连接。此项不验证代码执行或队列处理。"},
] as const;

type Key=typeof services[number]["key"];
export type SampleNode={name:string;last:number}&Record<Key,string>;
export type Snapshot={at:number;nodes:SampleNode[]};
export type State="healthy"|"failed"|"missing"|"partial";
export const stateText={healthy:"运行正常",failed:"检查失败",missing:"无数据",partial:"数据不全"};
export function valid(snapshot:Snapshot){
  return Number.isFinite(snapshot?.at) && Array.isArray(snapshot.nodes) && snapshot.nodes.length>0 &&
    snapshot.nodes.every(n=>n && typeof n.name==="string" && Number.isFinite(n.last) &&
      services.every(s=>typeof n[s.key]==="string" && /^[01-]{1440}$/.test(n[s.key])));
}
export function combine(states:State[]):State{
  if(states.includes("failed"))return "failed";
  if(!states.length||states.every(s=>s==="missing"))return "missing";
  return states.every(s=>s==="healthy")?"healthy":"partial";
}
export function current(n:SampleNode,key:Key,now:number):State{
  if(!n.last||now-n.last>120)return "missing";
  const recent=n[key].slice(-3).replaceAll("-","").at(-1);
  return recent==="1"?"healthy":recent==="0"?"failed":"missing";
}
export function summarize(nodes:SampleNode[],key:Key,minutes:number){
  const width=minutes/60;
  let total=0,passed=0;
  const ranges=Array.from({length:60},(_,i)=>{
    let ok=0,bad=0;
    const begin=1440-minutes+i*width;
    for(const n of nodes){
      for(const c of n[key].slice(begin,begin+width)){
        if(c==="1")ok++;
        if(c==="0")bad++;
      }
    }
    passed+=ok;total+=ok+bad;
    const state:State=bad?"failed":!ok?"missing":ok<width*nodes.length?"partial":"healthy";
    return {ok,bad,state};
  });
  return {ranges,total,passed};
}

export function incidents(snapshot:Snapshot,minutes:number){
  const result:{service:string;node:string;start:number;last:number;outcome:string}[]=[];
  const end=Math.floor(snapshot.at/60)*60;
  for(const service of services)for(const n of snapshot.nodes){
    const series=n[service.key];
    for(let i=1440-minutes;i<1440;i++){
      if(series[i]!=="0")continue;
      const first=i;
      while(series[i+1]==="0")i++;
      const outcome=series[i+1]==="1"?"已恢复":series.slice(i+1).includes("1")?"后续检查正常":
        i>=1437&&current(n,service.key,snapshot.at)==="failed"?"仍有异常":"后续状态未知";
      result.push({service:service.title,node:n.name,start:end-(1439-first)*60,last:end-(1439-i)*60,outcome});
    }
  }
  return result.sort((a,b)=>b.last-a.last);
}
