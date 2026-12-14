import { EditorView } from "@codemirror/view";
import { syntaxHighlighting, HighlightStyle } from "@codemirror/language";
import { tags } from "@lezer/highlight";

export const darkEditor = EditorView.theme({
  "&": {backgroundColor:"#172338",color:"#e3eeff",borderRadius:"12px",overflow:"hidden"},
  ".cm-scroller": {minHeight:"220px",maxHeight:"60vh",fontFamily:"Consolas,monospace",lineHeight:"1.65"},
  ".cm-content": {caretColor:"white",paddingBlock:"14px"},
  ".cm-gutters": {backgroundColor:"#172338",color:"#9aafcd",border:"0",paddingInline:"6px"},
  ".cm-activeLine, .cm-activeLineGutter": {backgroundColor:"#22324c"},
  ".cm-cursor": {borderLeftColor:"white"},
  "&.cm-focused .cm-selectionBackground, .cm-selectionBackground": {backgroundColor:"#345482"},
  "&.cm-focused": {outline:"3px solid #4079f7",outlineOffset:"2px"}
}, {dark:true});
export const codeColors = syntaxHighlighting(HighlightStyle.define([
  {tag:[tags.keyword,tags.typeName],color:"#c2b1ff"},
  {tag:[tags.number,tags.bool],color:"#ffcb86"},
  {tag:tags.string,color:"#93ebd4"},
  {tag:tags.comment,color:"#adc0da",fontStyle:"italic"},
  {tag:tags.function(tags.variableName),color:"#92d3ff"}
]));
