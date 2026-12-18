import { ApiError, readResponse, send } from "@four-check/http-client";
import { request } from "../auth/api";

export type DocumentKind = "reports" | "disciplines" | "my-disciplines";
export type DocumentItem = { id: string; title: string; number: string; date: string; semesterName: string; weekNo: number; finalized: boolean; typeName: string };
type Page = { items: DocumentItem[]; total: number; page: number; pageSize: number };
export type Manifest = { version: string; pageCount: number };
function invalid(): never { throw new ApiError(502, "INVALID_RESPONSE", "公示信息不完整，请重试。"); }
function path(kind: DocumentKind) { return kind === "my-disciplines" ? "/disciplines" : `/api/v1/public/${kind}`; }
async function get<T>(kind: DocumentKind, suffix: string, signal: AbortSignal, format: "json" | "blob" = "json"): Promise<T> {
  if (kind === "my-disciplines") return request<T>(path(kind) + suffix, { signal, cache: "no-store" }, format);
  return readResponse<T>(await send(path(kind) + suffix, { signal, cache: "no-store" }, null), format);
}
export async function listDocuments(kind: DocumentKind, signal: AbortSignal) {
  const items: DocumentItem[] = [];
  for (let page = 1; ; page++) {
    const p = await get<Page>(kind, `?page=${page}&pageSize=100`, signal);
    if (!p || !Array.isArray(p.items) || !Number.isInteger(p.total) || p.total < 0 || p.page !== page || !Number.isInteger(p.pageSize) || p.pageSize < 1 || (!p.items.length && items.length < p.total)) invalid();
    if (p.items.some(i => !i || typeof i.id !== "string" || !i.id || typeof i.title !== "string" || typeof i.date !== "string" || typeof i.semesterName !== "string" || typeof i.typeName !== "string" || typeof i.number !== "string" || typeof i.finalized !== "boolean" || typeof i.weekNo !== "number")) invalid();
    items.push(...p.items);
    if (items.length >= p.total) return items;
  }
}
export async function manifest(kind: DocumentKind, id: string, signal: AbortSignal) {
  const result = await get<Manifest>(kind, `/${encodeURIComponent(id)}/preview`, signal);
  if (!result || !result.version || !Number.isInteger(result.pageCount) || result.pageCount < 1) invalid();
  return result;
}
export function pageImage(kind: DocumentKind, id: string, version: string, page: number, signal: AbortSignal) {
  return get<Blob>(kind, `/${encodeURIComponent(id)}/preview/${page}?version=${encodeURIComponent(version)}`, signal, "blob");
}
