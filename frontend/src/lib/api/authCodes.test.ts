import { describe, it, expect } from "vitest"

import { isAuthErrorCode } from "./authCodes"

describe("isAuthErrorCode", () => {
  it.each(["TOKEN_MISSING", "TOKEN_EXPIRED", "TOKEN_INVALID"])("is true for %s (dead session)", (code) => {
    expect(isAuthErrorCode(code)).toBe(true)
  })

  it.each(["FORBIDDEN", "VALIDATION_ERROR", "UNKNOWN", "UNAUTHORIZED"])("is false for %s", (code) => {
    expect(isAuthErrorCode(code)).toBe(false)
  })
})
