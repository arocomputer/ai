// Supply a single private key from a trusted absolute path on Linux or macOS.
import { constants } from "node:fs"
import { open } from "node:fs/promises"
import { isAbsolute } from "node:path"

export function keyFile(path: string) {
  if (!isAbsolute(path) || !process.geteuid || !constants.O_NOFOLLOW)
    throw new Error("Expected an absolute key path on a POSIX system")
  const uid = process.geteuid()
  return async () => {
    const file = await open(path, constants.O_RDONLY | constants.O_NOFOLLOW | constants.O_NONBLOCK)
    try {
      const info = await file.stat()
      if (!info.isFile() || info.uid !== uid || info.nlink !== 1 || (info.mode & 0o077) !== 0)
        throw new Error("Use a private file owned by you (0600, no links)")
      if (info.size > 8192) throw new Error("Key file too large")
      const value = (await file.readFile("utf8")).replace(/\r?\n$/, "")
      if (!/^[!-~]+$/.test(value)) throw new Error("Expected a single API key")
      return value
    } finally {
      await file.close()
    }
  }
}
