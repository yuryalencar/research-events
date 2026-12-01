import { describe, it, expect } from "vitest"

import { checkPasswordComplexity, pickableTopics } from "./utils"
import type { Topic } from "@/types/api"

describe("checkPasswordComplexity", () => {
  it("returns all true for a fully valid password", () => {
    const result = checkPasswordComplexity("Secure@1")
    expect(result).toEqual({
      minLength: true,
      hasUppercase: true,
      hasLowercase: true,
      hasSpecial: true,
    })
  })

  it("returns minLength:false for a short password", () => {
    const result = checkPasswordComplexity("Ab@1")
    expect(result.minLength).toBe(false)
    expect(result.hasUppercase).toBe(true)
    expect(result.hasLowercase).toBe(true)
    expect(result.hasSpecial).toBe(true)
  })

  it("returns hasUppercase:false when no uppercase letter present", () => {
    const result = checkPasswordComplexity("secure@1")
    expect(result.hasUppercase).toBe(false)
    expect(result.minLength).toBe(true)
    expect(result.hasLowercase).toBe(true)
    expect(result.hasSpecial).toBe(true)
  })

  it("returns hasLowercase:false when no lowercase letter present", () => {
    const result = checkPasswordComplexity("SECURE@1")
    expect(result.hasLowercase).toBe(false)
    expect(result.minLength).toBe(true)
    expect(result.hasUppercase).toBe(true)
    expect(result.hasSpecial).toBe(true)
  })

  it("returns hasSpecial:false when no special character present", () => {
    const result = checkPasswordComplexity("Secure12")
    expect(result.hasSpecial).toBe(false)
    expect(result.minLength).toBe(true)
    expect(result.hasUppercase).toBe(true)
    expect(result.hasLowercase).toBe(true)
  })

  it("returns all false for an empty string", () => {
    const result = checkPasswordComplexity("")
    expect(result).toEqual({
      minLength: false,
      hasUppercase: false,
      hasLowercase: false,
      hasSpecial: false,
    })
  })
})

describe("pickableTopics", () => {
  const active: Topic = { id: 1, slug: "cs", name: "CS", retired_at: null }
  const retiredInUse: Topic = { id: 2, slug: "old", name: "Old", retired_at: "2026-01-01T00:00:00Z" }
  const retiredUnused: Topic = { id: 3, slug: "gone", name: "Gone", retired_at: "2026-01-01T00:00:00Z" }
  const all = [active, retiredInUse, retiredUnused]

  it("keeps active Topics and drops retired ones nobody selected", () => {
    expect(pickableTopics(all, [])).toEqual([active])
  })

  it("keeps a retired Topic that is already selected, so it can be shown or unchecked", () => {
    expect(pickableTopics(all, ["old"])).toEqual([active, retiredInUse])
  })

  it("treats a missing retired_at as active", () => {
    const legacy: Topic = { id: 4, slug: "legacy", name: "Legacy" }
    expect(pickableTopics([legacy], [])).toEqual([legacy])
  })
})
