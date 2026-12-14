import { it, expect } from "vitest";
import { ApiError } from "@four-check/http-client";
import { recoveryPhase } from "./recovery";

it("separates disabled auth from expired and transient sessions", () => {
  expect(recoveryPhase(new ApiError(503, "STUDENT_AUTH_UNAVAILABLE", ""))).toBe(
    "unavailable",
  );
  expect(recoveryPhase(new ApiError(401, "STUDENT_AUTH_FAILED", ""))).toBe(
    "ready",
  );
  expect(recoveryPhase(new ApiError(503, "REQUEST_FAILED", ""))).toBe("failed");
  expect(recoveryPhase(new TypeError("offline"))).toBe("failed");
});
