import {afterEach,expect,it,vi} from "vitest";
import {cleanup,fireEvent,render,screen} from "@testing-library/react";
import {Dashboard} from "./Dashboard";
import {combine,current,incidents,summarize,valid,type SampleNode} from "./metrics";

const at=1797210000;
const sample=(suffix:string)=>suffix.padStart(1440,"-");
function node(name:string,suffix:string):SampleNode{
  const series=sample(suffix);
  return {name,last:at,api:series,cache:series,database:series,sandbox:series};
}
afterEach(()=>{cleanup();vi.unstubAllGlobals()});

it("does not turn missing or outdated measurements into successful checks",()=>{
  const a=node("vm2","111"),b=node("vm3","-0-");
  const hour=summarize([a,b],"api",60);
  expect(hour.total).toBe(4);
  expect(hour.passed).toBe(3);
  expect(hour.ranges.slice(-4).map(r=>r.state)).toEqual(["missing","partial","failed","partial"]);
  expect(summarize([a,b],"api",1440).ranges[59].state).toBe("failed");
  expect(current(a,"api",at+121)).toBe("missing");
  expect(combine(["healthy","missing"])).toBe("partial");
  expect(valid({at,nodes:[{...b,api:"broken"}]})).toBe(false);
  expect(summarize([],"api",60).total).toBe(0);
});

it("groups consecutive failures and distinguishes missing follow-ups from recovery",()=>{
  const n=node("vm2","111");
  n.sandbox=sample("00100-");
  n.last=at-60;
  const rows=incidents({at,nodes:[n]},60);
  expect(rows.map(x=>x.outcome)).toEqual(["仍有异常","已恢复"]);
  n.last=at-180;
  expect(incidents({at,nodes:[n]},60)[0].outcome).toBe("后续状态未知");
});

it("exposes only measured history and allows changing periods",async()=>{
  const data={at,nodes:[node("vm2","1"),node("vm3","1")]};
  data.nodes[0].database=sample("0"+"1".repeat(60));
  vi.stubGlobal("fetch",vi.fn(async()=>new Response(JSON.stringify({code:0,data}))));
  render(<Dashboard status={{kind:"ready",node:"vm2"}} cluster attempt={1} retry={()=>{}}/>);
  await screen.findByText("所有监测项运行正常");
  expect(screen.queryByText("已恢复")).toBeNull();
  fireEvent.click(screen.getByRole("button",{name:"近 24 小时"}));
  expect(screen.getByText("已恢复")).toBeTruthy();
  expect(screen.getAllByRole("slider")).toHaveLength(4);
});

it("ignores pointer movement before a strip has a layout width",()=>{
  render(<Dashboard status={{kind:"ready",node:"vm2"}} cluster={false} attempt={0} retry={()=>{}}/>);
  const slider=screen.getAllByRole("slider")[0];
  fireEvent.pointerMove(slider,{clientX:0});
  expect((slider as HTMLInputElement).value).toBe("59");
  expect(document.querySelector(".sample-hint")).toBeNull();
});
