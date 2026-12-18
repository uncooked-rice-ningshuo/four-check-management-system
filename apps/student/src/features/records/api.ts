import { ApiError } from "@four-check/http-client";
import { request } from "../auth/api";

export const statuses = {
  PENDING: "已提交",
  APPROVED: "核验完成",
  REJECTED: "已拒绝",
  WITHDRAWN: "已撤回",
  APPLIED: "已同意",
  PUBLISHED: "已同意",
};
type Application = {
  id: string;
  version: number;
  status: keyof typeof statuses;
  description: string;
  periods: number[];
  studentMessage?: string;approvedPeriods?:number[];originalPeriods?:number[];expiredProof?:boolean;
  submittedAt: string;
  attachments: { id: string }[];
};
export type StudentRecord = {
  id: string;
  publicationVersionId: string;
  semesterId: string;
  semesterName: string;
  currentSemester?: boolean;
  weekId: string;
  weekName: string;
  inspectionTypeCode: string;
  inspectionTypeName: string;
  occurredAt: string;
  className: string;
  courseName?: string;
  periods: number[];
  classroom?: string;
  dormitory?: string;
  originalHours?: number;
  effectiveAmount?: number;
  amountUnit?: string;
  canApply: boolean;
  application?: Application;
};
type Page = {
  calendar?: { semesterId: string; semesterName: string; currentSemester: boolean; weeks: number[] }[];
  items: StudentRecord[];
  total: number;
  page: number;
  pageSize: number;
  published?: boolean;
};
function invalid(): never {
  throw new ApiError(502, "INVALID_RESPONSE", "记录信息不完整，请刷新重试。");
}
export function checkPage(p: Page) {
  if (
    !p ||
    !Array.isArray(p.items) ||
    !Number.isInteger(p.total) ||
    p.total < p.items.length ||
    !Number.isInteger(p.page) ||
    p.page < 1 ||
    !Number.isInteger(p.pageSize) ||
    p.pageSize < 1
  )
    invalid();
  if (p.calendar !== undefined && (!Array.isArray(p.calendar) || p.calendar.some(t =>
    !t?.semesterId || typeof t.semesterName !== "string" || !t.semesterName ||
    typeof t.currentSemester !== "boolean" || !Array.isArray(t.weeks) ||
    t.weeks.some(w => !Number.isInteger(w) || w < 1)
  ))) invalid();
  for (const r of p.items) {
    if (
      !r?.id ||
      !r.publicationVersionId ||
      !r.inspectionTypeCode ||
      !r.inspectionTypeName ||
      !r.occurredAt ||
      Number.isNaN(Date.parse(r.occurredAt)) ||
      !Array.isArray(r.periods) ||
      typeof r.canApply !== "boolean"
    )
      invalid();
    const a = r.application;
    if (
      a &&
      (!a.id ||
        !Number.isInteger(a.version) ||
        !Object.hasOwn(statuses, a.status) ||
        !Array.isArray(a.attachments) ||
        !Array.isArray(a.periods) ||
        typeof a.description !== "string" ||
        !a.submittedAt)
    )
      invalid();
  }
  return p;
}
export async function getRecords(signal: AbortSignal, finalized = false) {
  const items: StudentRecord[] = [];
  for (let page = 1; ; page++) {
    const p = checkPage(
      await request<Page>("/records?page=" + page + "&pageSize=100&finalized=" + finalized, {
        signal,
        cache: "no-store",
      }),
    );
    if (p.page !== page || (!p.items.length && items.length < p.total))
      invalid();
    items.push(...p.items);
    if (items.length >= p.total) return { items, published: p.published, calendar: p.calendar };
  }
}
export function checkImages(files: File[]) {
  if (files.length > 3) return "最多选择 3 张图片";
  if (
    files.some(
      (f) => !["image/jpeg", "image/png", "image/webp"].includes(f.type),
    )
  )
    return "请选择 JPG、PNG 或 WebP 图片";
  if (files.some((f) => !f.size || f.size > 5 * 1024 * 1024))
    return "图片不能为空或超过 5 MiB";
  return "";
}
export function readImage(id: string, signal: AbortSignal) {
  return request<Blob>(
    "/removal-attachments/" + encodeURIComponent(id),
    { signal, cache: "no-store" },
    "blob",
  );
}
// The API validates decoded JPEG/PNG bytes. Convert browser-selected WebP
// locally to avoid sending an unsupported format or trusting its extension.
export async function prepareImage(file: File) {
  if (file.type !== "image/webp") return file;
  try {
    const image = await createImageBitmap(file);
    try {
      if (image.width * image.height > 40000000) throw Error();
      const canvas = document.createElement("canvas");
      canvas.width = image.width;
      canvas.height = image.height;
      const context = canvas.getContext("2d");
      if (!context) throw Error();
      context.drawImage(image, 0, 0);
      const blob = await new Promise<Blob | null>((resolve) =>
        canvas.toBlob(resolve, "image/png"),
      );
      if (!blob || blob.size > 5 * 1024 * 1024) throw Error();
      return new File([blob], "proof.png", { type: "image/png" });
    } finally {
      image.close();
    }
  } catch {
    throw new ApiError(
      400,
      "IMAGE_INVALID",
      "无法转换这张图片，请选择 5 MiB 以内的 JPG 或 PNG。",
    );
  }
}
export async function upload(file: File) {
  const body = new FormData();
  body.append("file", file);
  const result = await request<{ id: string }>("/removal-attachments", {
    method: "POST",
    body,
  });
  if (!result?.id) invalid();
  return result.id;
}
export function submit(
  r: StudentRecord,
  description: string,
  periods: number[],
  attachmentIds: string[],
  key: string,
) {
  const a = r.application;
  return request(
    "/removal-applications" +
      (a ? "/" + encodeURIComponent(a.id) + "/resubmit" : ""),
    {
      method: "POST",
      headers: { "Idempotency-Key": key },
      body: JSON.stringify({
        ...(a ? { version: a.version } : { recordId: r.id }),
        publicationVersionId: r.publicationVersionId,
        description: description.trim(),
        periods,
        attachmentIds,
      }),
    },
  );
}
export function withdraw(a: Application) {
  return request(
    "/removal-applications/" + encodeURIComponent(a.id) + "/withdraw",
    { method: "POST", body: JSON.stringify({ version: a.version }) },
  );
}
