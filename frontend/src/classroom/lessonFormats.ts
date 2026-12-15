export const formats = { markdown:"Markdown", slide_md:"Markdown 幻灯片", docx:"Word 文档", slide_pdf:"PDF 幻灯片", slide_pptx:"PowerPoint 幻灯片" } as const;
export type Format = keyof typeof formats;
