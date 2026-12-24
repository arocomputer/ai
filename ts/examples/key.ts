// Supply one provider’s credential from a trusted absolute path on Linux or macOS.
import { constants } from "node:fs"
import { open } from "node:fs/promises"
import { isAbsolute } from "node:path"

export function keyFile(path: string, provider?: string) {
  if (!isAbsolute(path) || !process.geteuid || !constants.O_NOFOLLOW)
    throw new Error("Expected an absolute key path on a POSIX system")
  const uid = process.geteuid()
  return async () => {
    const file = await open(path, constants.O_RDONLY | constants.O_NOFOLLOW | constants.O_NONBLOCK)
    try {
      const info = await file.stat()
      if (!info.isFile() || info.uid !== uid || info.nlink !== 1 || (info.mode & 0o077) !== 0)
        throw new Error("Use a private file owned by you (0600, no links)")
      const limit = provider === undefined ? 8192 : 1 << 20
      if (info.size > limit) throw new Error("Key file too large")
      const text = await file.readFile("utf8")
      const value = provider === undefined ? text.replace(/\r?\n$/, "") : savedKey(text, provider)
      if (value.length > 8192 || !/^[!-~]+$/.test(value) || value.startsWith("{") || value.startsWith("["))
        throw new Error("Expected a single API key")
      return value
    } finally {
      await file.close()
    }
  }
}

function savedKey(text: string, provider: string): string {
  let accounts
  try {
    accounts = JSON.parse(text)
  } catch {
    throw new Error("Invalid auth.json")
  }
  const account = accounts && Object.hasOwn(accounts, provider) ? accounts[provider] : undefined
  if (account && typeof account === "object") {
    const fields = Object.keys(account).length
    if (fields === 1 && typeof account.api_key === "string") return account.api_key
    if (fields === 2 && account.type === "api" && typeof account.key === "string") return account.key
  }
  throw new Error("Missing saved API key for " + provider)
}
