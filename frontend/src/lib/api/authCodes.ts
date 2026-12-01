// --- Constants ---

// Codes that confirm the session is fully gone: both access and refresh tokens
// are invalid. Seen after apiPrivateRequest's automatic refresh attempt, any of
// these means the user must sign in again. Kept apart from errors.ts so hooks can
// import it without pulling in the toast helper (and so test mocks of errors.ts
// do not hide it).
const AUTH_ERROR_CODES: ReadonlySet<string> = new Set(["TOKEN_MISSING", "TOKEN_EXPIRED", "TOKEN_INVALID"])

// --- Public API ---

function isAuthErrorCode(code: string): boolean {
  return AUTH_ERROR_CODES.has(code)
}

// --- Export ---

export { isAuthErrorCode }
