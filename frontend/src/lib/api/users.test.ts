import { describe, it, expect, vi } from "vitest"

import { apiPrivateRequest } from "./client"
import { updatePassword, validateSession } from "./users"

vi.mock("./client", () => ({ apiPrivateRequest: vi.fn() }))

describe("updatePassword", () => {
  it("patches /api/v1/users/me/password with the input", async () => {
    vi.mocked(apiPrivateRequest).mockResolvedValue(undefined)
    const input = { current_password: "a", new_password: "b", new_password_confirmation: "b" }

    await updatePassword(input)

    expect(apiPrivateRequest).toHaveBeenCalledWith("/api/v1/users/me/password", {
      method: "PATCH",
      body: JSON.stringify(input),
    })
  })
})

describe("validateSession", () => {
  it("gets /api/v1/users/me and returns the session user", async () => {
    const user = { id: 1, name: "Ada", email: "ada@example.org", role: "admin" }
    vi.mocked(apiPrivateRequest).mockResolvedValue(user)

    expect(await validateSession()).toEqual(user)
    expect(apiPrivateRequest).toHaveBeenCalledWith("/api/v1/users/me")
  })
})
