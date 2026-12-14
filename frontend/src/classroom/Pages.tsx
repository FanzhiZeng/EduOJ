export function Pages({page,total,size,go}:{page:number;total:number;size:number;go:(p:number)=>void}) {
  const pages=Math.ceil(total/size);
  if(pages<2)return null;
  return <nav aria-label="分页" className="dir-paging">
    <button type="button" className="quiet" disabled={page<=1} onClick={()=>go(page-1)}>上一页</button>
    <span aria-live="polite">第 {page} / {pages} 页</span>
    <button type="button" className="quiet" disabled={page>=pages} onClick={()=>go(page+1)}>下一页</button>
  </nav>;
}
