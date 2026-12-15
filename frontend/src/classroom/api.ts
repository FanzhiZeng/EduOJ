export type Account = { must_change_password?:boolean; id: number; username: string; display_name: string; global_role: string };
export type Course = {
  id:number; title:string; status:string; role:string; slug?:string; has_cover?:boolean; visibility?:"public"|"private";
  revision?:number; archived_at?:string|null; learning_open?:boolean;
  enrollment_mode?:"manual"|"self"|"invite";
};
export type Choice = {
  source_id?:number;source_revision?:number;id:number;lesson_id:number;type:"single_choice"|"multiple_choice";title:string;prompt_md:string;options:string[];
  correct?:number[];explanation_md?:string;partial_credit:boolean;max_score:number;revision:number;is_visible:boolean; effective_visible?:boolean; purpose?:"practice"|"graded"};
export type ChoiceAttempt = {id:number;revision:number;score:number;max_score:number;status:"correct"|"partial"|"incorrect";
  answer:number[];options:string[];prompt_md:string;explanation_md:string};
export type Language = "python3"|"c"|"cpp";
export type Detail = Course & {
  choices?:Choice[];
  description?:string; join_code?:string; invite_required?:boolean;
  chapters?:{id:number;title:string;sort_order:number;is_visible:boolean;is_free_preview:boolean}[];
  lessons: { id: number; title: string; content_md: string | null; revision: number; is_visible: boolean; asset_visible?:boolean; effective_visible?:boolean; content_type?:import("./Courseware").Format; chapter_id?:number; sort_order?:number; is_free_preview?:boolean; asset_id?:number; filename?:string }[];
  exercises: { id: number; source_id?:number;source_revision?:number; testcase_version?:number;case_count?:number;checker_code?:string;lesson_id: number; title: string; prompt_md: string;
    revision?:number; max_score?:number; is_visible?:boolean; effective_visible?:boolean; purpose?:"practice"|"graded"; languages?:Language[]; starter_codes?:Partial<Record<Language,string>>; template_version?:number;
    time_limit_ms: number; memory_limit_mb: number; samples: { input: string; output: string }[] }[];
};
export type Verdict = { id: number; status: string; score: number | null; judge_node: string | null; compile_output?:string;
  cases: {case_no: number; status: string; time_ms: number; memory_kb: number; note?:string}[] };

export class ApiError extends Error {
  constructor(readonly status: number, message: string) { super(message); }
}

let accessToken = "";
let generation = 0;
let refreshing: Promise<void> | undefined;

async function request<T>(path: string, method: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const timeout = AbortSignal.timeout(10000);
  const response = await fetch("/api/v1" + path, {
    method, credentials: "same-origin", cache: "no-store",
    signal: signal ? AbortSignal.any([signal, timeout]) : timeout,
    headers: { ...(body === undefined ? {} : {"Content-Type": "application/json"}),
      ...(accessToken ? { Authorization: "Bearer " + accessToken } : {}) },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const data = await response.json().catch(() => null);
  if (!response.ok || !data || data.code !== 0) throw new ApiError(response.status, typeof data?.message === "string" ? data.message : "请求失败（HTTP " + response.status + "）");
  return data.data as T;
}
async function refresh() {
  if (!refreshing) {
    const start = generation;
    refreshing = request<{access_token: string}>("/auth/refresh","POST").then(result => {
      if (generation === start) accessToken = result.access_token;
    }).finally(() => { refreshing = undefined; });
  }
  return refreshing;
}
export async function api<T>(path: string, method = "GET", body?: unknown, signal?: AbortSignal): Promise<T> {
  try { return await request<T>(path,method,body,signal); }
  catch (e) {
    if (!(e instanceof ApiError) || e.status !== 401 || signal?.aborted) throw e;
    await refresh();
    return request<T>(path, method, body, signal);
  }
}
export async function login(name: string, password: string) {
  const data = await request<{access_token: string}>("/auth/login","POST",{login:name,password});
  generation++; accessToken = data.access_token;
  return api<Account>("/me");
}
export async function register(username: string, email: string, password: string) {
  await request("/auth/register","POST",{username,email,password});
}
export function forgetSession() { generation++; accessToken = ""; }
export async function logout() {
  await request("/auth/logout","POST");
  forgetSession();
}
export function explain(e: unknown) {
  if (e instanceof ApiError) return e.message;
  if (e instanceof DOMException && e.name === "TimeoutError") return "请求超时，请重试。";
  return "暂时无法连接教学服务，请重试。";
}

export async function binary(path:string,init:RequestInit={},signal?:AbortSignal):Promise<Response>{
  const timeout=AbortSignal.timeout(120000);
  const send=()=>fetch("/api/v1"+path,{...init,credentials:"same-origin",cache:"no-store",
    signal:signal?AbortSignal.any([signal,timeout]):timeout,
    headers:{...init.headers,...(accessToken?{Authorization:"Bearer "+accessToken}:{})}});
  let r=await send();
  if(r.status===401 && accessToken && !signal?.aborted){await refresh();r=await send();}
  if(!r.ok){const d=await r.json().catch(()=>null);throw new ApiError(r.status,d?.message|| "文件请求失败（HTTP "+r.status+"）");}
  return r;
}
