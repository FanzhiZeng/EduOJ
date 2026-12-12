import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {Review} from "./Review";
import {readUpdates,watchSubmission} from "./watchSubmission";
import {forgetSession,type Detail} from "./api";

afterEach(()=>{cleanup();forgetSession();vi.restoreAllMocks();vi.unstubAllGlobals()});

const course:Detail={id:1,title:"基础",role:"ta",status:"published",lessons:[],exercises:[
  {id:2,title:"求和",prompt_md:"",samples:[],lesson_id:1,time_limit_ms:1000,memory_limit_mb:128}
]};
function response(data:unknown,status=200){
  return new Response(JSON.stringify({code:status>=400?1:0,message:"正在判题",data}),{status});
}

it("filters reviews, inspects source and history, confirms whole exercise scope and reports a busy submission",async()=>{
  const posts:string[]=[];
  const fetcher=vi.fn(async (path:string,init:RequestInit)=>{
    if(init.method==="POST"){
      posts.push(path);
      return path.includes("/exercises/")?response({queued:2},202):response(null,409);
    }
    if(path.endsWith("/runs"))return response({source_code:"print(42)",current_run_id:5,runs:[
      {run_id:5,trigger_type:"rejudge",status:"AC",score:100,max_score:100,reason:"新测试点",cases:[]},
      {run_id:4,trigger_type:"submit",status:"WA",score:0,max_score:100,cases:[]}
    ]});
    return response([{id:3,username:"demo",title:"求和",language:"python3",status:"AC",score:100,max_score:100,is_trial:true}]);
  });
  vi.stubGlobal("fetch",fetcher);
  const confirm=vi.spyOn(window,"confirm").mockReturnValue(false);
  render(<Review course={course}/>);
  fireEvent.change(screen.getByLabelText("编程题"),{target:{value:"2"}});
  fireEvent.change(screen.getByLabelText("学生"),{target:{value:"孙 & 陈"}});
  fireEvent.click(screen.getByText("筛选"));
  fireEvent.click(await screen.findByText("#3"));
  expect(screen.getByText("试答")).toBeTruthy();
  expect(fetcher.mock.calls.some(([url])=>url.includes("exercise=2&student=%E5%AD%99+%26+%E9%99%88"))).toBe(true);
  expect(await screen.findByText("print(42)")).toBeTruthy();
  expect(screen.getByText(/新测试点/)).toBeTruthy();
  expect(screen.getByText(/当前有效/)).toBeTruthy();
  const button=screen.getByText("重判提交 #3");
  fireEvent.click(button);expect(posts).toEqual([]);
  confirm.mockReturnValue(true);
  fireEvent.click(button);
  expect((await screen.findByRole("alert")).textContent).toContain("正在判题");
  fireEvent.click(screen.getByText(/整题重判 ·/));
  fireEvent.click(screen.getByText("重判《求和》全部提交"));
  expect(await screen.findByText(/共 2 份/)).toBeTruthy();
  expect(posts).toEqual(["/api/v1/submissions/3/rejudge","/api/v1/exercises/2/rejudge"]);
});

it("assembles fragmented SSE and reloads the final result without polling during the stream",async()=>{
  const bytes=new TextEncoder().encode(': 心跳\n\ndata: {"id":3,"run_id":4,"status":"Judging"}\n\ndata: {"id":3,"run_id":4,"status":"AC"}\n\n');
  const stream=()=>new ReadableStream<Uint8Array>({start(c){for(const b of bytes)c.enqueue(Uint8Array.of(b));c.close()}});
  const events:string[]=[];
  await readUpdates(stream(),3,e=>events.push(e.status));
  expect(events).toEqual(["Judging","AC"]);
  const fetcher=vi.fn(async(path:string)=>path.includes("/stream?")
    ? new Response(stream(),{headers:{"content-type":"text/event-stream"}})
    :response({id:3,status:"AC",score:100,cases:[]}));
  vi.stubGlobal("fetch",fetcher);
  const results:string[]=[],fail=vi.fn();
  const stop=watchSubmission(3,r=>results.push(r.status),fail);
  await waitFor(()=>expect(results).toEqual(["Judging","AC"]));
  stop();
  expect(fail).not.toHaveBeenCalled();
  expect(fetcher.mock.calls.map(([url])=>url)).toEqual(["/api/v1/submissions/stream?id=3","/api/v1/submissions/3"]);
});
