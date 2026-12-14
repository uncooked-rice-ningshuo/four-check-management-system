import { ApiError } from "@four-check/http-client";

export function message(error: unknown) {
  return error instanceof ApiError
    ? error.message
    : "暂时无法连接，请稍后重试。";
}
