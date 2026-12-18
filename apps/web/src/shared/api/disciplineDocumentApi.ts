import { apiRequest } from './httpClient'
import type { WordTemplateDocument } from './reportOutputApi'

export type DisciplineTemplate = {ruleId:string;groupKey:string;authorityNumber?:string;clauseReference?:string;unit?:string;exampleAmount?:string;tierCode?:string;tierName?:string;templateId?:string;sourceTemplateId?:string;name:string;revision:number;document?:WordTemplateDocument}
export type DocumentVariant = 'letterhead' | 'plain' | 'both'
export type DocumentRequest = {variant?:DocumentVariant;templateId?:string;decisionDate:string;issueDate:string;issueNumber:string}
export type ArchiveDocumentPreview = {sealPng?:string;document:WordTemplateDocument; templateId:string; editions:{id:string;revision:number}[];fields:Record<string,string>;missing:string[]}
const url='/discipline/document-templates'
export const disciplineDocumentApi={
  list:()=>apiRequest<{sealPng?:string;items:DisciplineTemplate[];sources?:DisciplineTemplate[]}>(url),
  save:(template:DisciplineTemplate)=>apiRequest<{saved:boolean}>(url,{method:'PUT',body:JSON.stringify(template)}),
  preview:(id:string,input:DocumentRequest)=>apiRequest<ArchiveDocumentPreview>('/discipline/archive/'+encodeURIComponent(id)+'/document/preview',{method:'POST',body:JSON.stringify(input)}),
  download:(id:string,input:DocumentRequest)=>apiRequest<Blob>('/discipline/archive/'+encodeURIComponent(id)+'/document',{method:'POST',body:JSON.stringify(input)},'blob'),
}

export type BatchDocumentRequest = Omit<DocumentRequest, 'issueNumber' | 'templateId'> & { caseIds: string[] }
export type BatchDocumentItem = {caseId: string; missing: string[]}

export function previewBatchDocuments(input: BatchDocumentRequest) {
  return apiRequest<{items: BatchDocumentItem[]}>('/discipline/archive/documents/preview', {method:'POST', body:JSON.stringify(input)})
}

export function downloadBatchDocuments(input: BatchDocumentRequest) {
  return apiRequest<Blob>('/discipline/archive/documents/download', {method:'POST', body:JSON.stringify(input)}, 'blob')
}
