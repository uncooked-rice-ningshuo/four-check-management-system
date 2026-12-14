/** A field-level validation issue returned by the API. */
export type ApiErrorDetail = { path: string; code: string; message: string }
/** The optional, stable fields of an API error response. */
export type ApiErrorBody = { code?: string; message?: string; details?: ApiErrorDetail[] }
/** A paginated list with the server's total and requested page metadata. */
export type PageResponse<T> = { items: T[]; total: number; page: number; pageSize: number }
