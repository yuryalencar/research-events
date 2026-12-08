import { describe, it, expect, vi, afterEach } from "vitest"

import { apiRequest, apiRequestWithMeta, apiPrivateRequestWithMeta, apiPrivateRequest, ApiError } from "./client"

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } })
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.unstubAllEnvs()
  vi.resetModules()
})

describe("request details", () => {
  it("sends a JSON content type only when there is a body", async () => {
    const fetchMock = vi.fn((_url: string, _init?: RequestInit) => Promise.resolve(json(200, { code: "OK", data: null })))
    vi.stubGlobal("fetch", fetchMock)

    await apiRequest("/x", { method: "POST", body: "{}" })
    await apiRequest("/x")

    expect(fetchMock.mock.calls[0]?.[1]?.headers).toMatchObject({ "Content-Type": "application/json" })
    expect(fetchMock.mock.calls[1]?.[1]?.headers).not.toHaveProperty("Content-Type")
  })

  it("apiRequestWithMeta fails when a list response has no pagination meta", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(json(200, { code: "OK", data: [] })))
    await expect(apiRequestWithMeta("/x")).rejects.toMatchObject({ code: "INTERNAL_ERROR" })
  })

  it("uses a relative URL when NEXT_PUBLIC_API_URL is not set", async () => {
    vi.stubEnv("NEXT_PUBLIC_API_URL", undefined as never)
    delete process.env.NEXT_PUBLIC_API_URL
    vi.resetModules()
    const fresh = await import("./client")
    const fetchMock = vi.fn().mockResolvedValue(json(200, { code: "OK", data: 1 }))
    vi.stubGlobal("fetch", fetchMock)

    await fresh.apiRequest("/api/v1/x")

    expect(fetchMock.mock.calls[0][0]).toBe("/api/v1/x")
  })
})

describe("authenticated list requests", () => {
  const expired = () => json(401, { code: "TOKEN_EXPIRED", error: { message: "expired" } })
  const page = () => json(200, { code: "OK", data: [1], meta: { total: 1, page: 1, page_size: 1, total_pages: 1 } })

  it("refreshes once on TOKEN_EXPIRED and retries", async () => {
    vi.stubGlobal("fetch", vi.fn()
      .mockResolvedValueOnce(expired())
      .mockResolvedValueOnce(json(200, { code: "OK", data: null }))
      .mockResolvedValueOnce(page()))
    expect(await apiPrivateRequestWithMeta("/x")).toMatchObject({ data: [1] })
  })

  it("throws the original error when the refresh fails", async () => {
    vi.stubGlobal("fetch", vi.fn()
      .mockResolvedValueOnce(expired())
      .mockResolvedValueOnce(json(401, { code: "TOKEN_INVALID", error: { message: "no" } })))
    await expect(apiPrivateRequestWithMeta("/x")).rejects.toMatchObject({ code: "TOKEN_EXPIRED" })
  })

  it("does not try to refresh for other errors", async () => {
    const fetchMock = vi.fn().mockResolvedValue(json(403, { code: "FORBIDDEN", error: { message: "no" } }))
    vi.stubGlobal("fetch", fetchMock)
    await expect(apiPrivateRequestWithMeta("/x")).rejects.toBeInstanceOf(ApiError)
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it("passes through an error that is not an ApiError", async () => {
    // A Response whose json() works but whose ok getter explodes is not a realistic server,
    // but it proves unexpected failures are rethrown untouched instead of being mistaken for a token problem.
    const broken = { status: 200, json: async () => ({}), get ok(): boolean { throw new TypeError("odd") } }
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(broken))
    await expect(apiPrivateRequestWithMeta("/x")).rejects.toBeInstanceOf(TypeError)
    await expect(apiPrivateRequest("/x")).rejects.toBeInstanceOf(TypeError)
  })
})
