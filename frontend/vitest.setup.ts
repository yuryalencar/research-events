// Node 25+ ships an experimental global `localStorage` that is undefined unless
// --localstorage-file is passed, and it shadows jsdom's. Give tests an in-memory
// Storage when the global is unusable, so they behave the same on every Node version.
if (typeof globalThis.localStorage?.clear !== "function") {
  const store = new Map<string, string>()
  const memoryStorage: Storage = {
    get length() {
      return store.size
    },
    clear: () => store.clear(),
    getItem: (key) => store.get(key) ?? null,
    key: (index) => Array.from(store.keys())[index] ?? null,
    removeItem: (key) => void store.delete(key),
    setItem: (key, value) => void store.set(key, String(value)),
  }
  Object.defineProperty(globalThis, "localStorage", { value: memoryStorage, configurable: true })
}
