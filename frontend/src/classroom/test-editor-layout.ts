import { afterAll, beforeAll } from "vitest";

// jsdom has no layout engine. Real selection geometry is exercised in Chrome.
const added: string[] = [];
beforeAll(()=>{
  for(const [name,measure] of Object.entries({
    getClientRects:()=>[],
    getBoundingClientRect:()=>new DOMRect(),
  })){
    if(!(name in Range.prototype)){
      Object.defineProperty(Range.prototype,name,{configurable:true,value:measure});
      added.push(name);
    }
  }
});
afterAll(()=>{for(const name of added)Reflect.deleteProperty(Range.prototype,name)});
