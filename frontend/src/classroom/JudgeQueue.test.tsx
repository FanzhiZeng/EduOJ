import {afterEach,it,expect,vi} from "vitest";
import {render,fireEvent,screen,cleanup,act,waitFor} from "@testing-library/react";
import {JudgeQueue} from "./JudgeQueue";

afterEach(()=>{cleanup();vi.useRealTimers();vi.unstubAllGlobals()});
const button=(name:string)=>screen.getByRole("button",{name});
const snapshot={
  at:"2026-12-14T02:03:00Z",total:1,page:1,page_size:20,nodes:["vm3"],
  counts:{pending:1,judging:2,expired:1,delayed:0,se:0},
  items:[{status:"Judging",issue:"expired",node:"vm3",run_id:37,submission_id:8,course:"程序设计",exercise:"整数求和",
    trigger_type:"rejudge",requested_at:"2026-12-14T02:00:00Z",lease_expires_at:"2026-12-14T02:02:00Z",dispatch_attempts:3}]
};
const ok=(data:unknown)=>new Response(JSON.stringify({code:0,data}));
it("shows no false zero on a failed stream read and never offers mutations",async()=>{
  const requests:string[]=[];
  vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit)=>{
    requests.push(init.method+" "+url);
    return ok({snapshot,configured_nodes:["vm2","vm3"],queue_available:false,queue_length:null});
  }));
  const view=render(<JudgeQueue active={false}/>);
  expect(requests).toHaveLength(0);
  view.rerender(<JudgeQueue active/>);
  await screen.findByText("不可用");
  expect(screen.getByRole("option",{name:"vm2"})).toBeTruthy();
  expect(screen.getByText("已超期 1 分 0 秒")).toBeTruthy();
  expect(screen.getByText("重判 #37")).toBeTruthy();
  expect(screen.getByText("2 次")).toBeTruthy();
  expect(screen.queryByRole("button",{name:/重判|取消|执行/})).toBeNull();
  fireEvent.change(screen.getByLabelText("判题节点"),{target:{value:"vm3"}});
  await screen.findByText("整数求和");
  fireEvent.click(screen.getByRole("button",{name:/判题机超期未交回/}));
  await screen.findByText("整数求和");
  fireEvent.change(screen.getByLabelText("搜索判题任务"),{target:{value:" 8 "}});
  fireEvent.click(screen.getByRole("button",{name:"查询"}));
  await screen.findByText("整数求和");
  expect(requests.every(req=>req.startsWith("GET /api/v1/admin/judge-queue?"))).toBe(true);
  expect(requests.at(-1)).toContain("q=8&filter=expired&node=vm3&page=1");
});

it("distinguishes a failed query from a healthy empty queue and retries",async()=>{
  const fetcher=vi.fn()
    .mockResolvedValueOnce(new Response("{}",{status:503}))
    .mockResolvedValueOnce(ok({queue_available:true,queue_length:0,snapshot:{...snapshot,items:[],total:0}}));
  vi.stubGlobal("fetch",fetcher);
  render(<JudgeQueue active/>);
  await screen.findByRole("alert");
  expect(screen.queryByText(/当前没有/)).toBeNull();
  fireEvent.click(screen.getByRole("button",{name:"刷新"}));
  await screen.findByText(/当前没有/);
  expect(screen.queryByRole("alert")).toBeNull();
});

it("keeps a late response from overriding newer filters and stops when inactive",async()=>{
  let late!:(r:Response)=>void;
  let signal:AbortSignal|undefined;
  const fetcher=vi.fn(async(_:string,init:RequestInit)=>{
    if(!signal){
      signal=init.signal!;
      return new Promise<Response>(resolve=>{late=resolve});
    }
    return ok({snapshot:{...snapshot,items:[],total:0},queue_available:true,queue_length:0});
  });
  vi.stubGlobal("fetch",fetcher);
  const view=render(<JudgeQueue active/>);
  fireEvent.click(screen.getByRole("button",{name:/排队中/}));
  await screen.findByText(/没有符合条件/);
  expect(signal?.aborted).toBe(true);
  await act(async()=>late(ok({snapshot})));
  expect(screen.queryByText("整数求和")).toBeNull();
  view.rerender(<JudgeQueue active={false}/>);
  fireEvent(document,new Event("visibilitychange"));
  await waitFor(()=>expect(fetcher).toHaveBeenCalledTimes(2));
});

it("uses the draft for a filter, keeps committed terms on paging and reuses the corrected page",async()=>{
  const calls:URLSearchParams[]=[];
  vi.stubGlobal("fetch",vi.fn(async(path:string)=>{
    calls.push(new URL(path,"https://test.invalid").searchParams);
    return ok({queue_available:true,queue_length:0,snapshot:{...snapshot,total:calls.length<3?21:1}});
  }));
  render(<JudgeQueue active/>);
  await screen.findByText("整数求和");
  fireEvent.change(screen.getByLabelText("搜索判题任务"),{target:{value:" 8 "}});
  fireEvent.change(screen.getByLabelText("判题节点"),{target:{value:"vm3"}});
  await screen.findByText("整数求和");
  fireEvent.change(screen.getByLabelText("搜索判题任务"),{target:{value:"9"}});
  fireEvent.click(button("下一页"));
  await screen.findByText("整数求和");
  expect(calls.map(q=>q.get("q"))).toEqual(["","8","8"]);
  fireEvent.click(button("刷新"));
  await waitFor(()=>expect(calls.map(q=>q.get("page"))).toEqual(["1","1","2","1"]));
  fireEvent.click(screen.getByRole("button",{name:/系统错误/}));
  await waitFor(()=>expect(calls.at(-1)?.get("q")).toBe("9"));
});
