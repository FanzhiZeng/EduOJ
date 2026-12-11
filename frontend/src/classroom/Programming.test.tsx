import {act,cleanup,fireEvent,render,screen} from "@testing-library/react";
import {EditorView} from "@codemirror/view";
import {afterEach,expect,it,vi} from "vitest";
import {Programming} from "./Programming";
import "./test-editor-layout";
import type {Detail} from "./api";

afterEach(()=>{cleanup();localStorage.clear();vi.restoreAllMocks()});
it("keeps independent drafts across languages and accounts and confirms template reset",()=>{
  const exercise:Detail["exercises"][number]={id:14,lesson_id:1,title:"sum",prompt_md:"",samples:[],time_limit_ms:1000,memory_limit_mb:64,languages:["c","cpp"],template_version:2,starter_codes:{c:"/* C */",cpp:"// C++"}};
  const props={exercise,canEdit:false,archived:false,onSent:()=>{},refresh:()=>{}};
  const ui=render(<Programming {...props} user={1}/>);
  const view=(label:string)=>EditorView.findFromDOM(screen.getByLabelText(label))!;
  const c=view("C17 代码");
  act(()=>c.dispatch({changes:{from:0,to:c.state.doc.length,insert:"int main(){}"}}));
  fireEvent.change(screen.getByLabelText("提交语言"),{target:{value:"cpp"}});
  expect(view("C++17 代码").state.doc.toString()).toBe("// C++");
  fireEvent.change(screen.getByLabelText("提交语言"),{target:{value:"c"}});
  expect(view("C17 代码").state.doc.toString()).toBe("int main(){}");
  const confirm=vi.spyOn(window,"confirm").mockReturnValue(false);
  fireEvent.click(screen.getByRole("button",{name:"重置为默认模板"}));
  expect(view("C17 代码").state.doc.toString()).toBe("int main(){}");
  ui.rerender(<Programming {...props} user={2}/>);
  expect(view("C17 代码").state.doc.toString()).toBe("/* C */");
  ui.rerender(<Programming {...props} user={1}/>);
  confirm.mockReturnValue(true);fireEvent.click(screen.getByRole("button",{name:"重置为默认模板"}));
  expect(view("C17 代码").state.doc.toString()).toBe("/* C */");
});
