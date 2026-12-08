import { describe, it, expect } from "vitest"

import { pickableTopics } from "./topics"
import type { Topic } from "@/types/api"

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
