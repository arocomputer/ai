// Repository rules: Markdown links resolve, and project skills match their folders.
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import { existsSync, readFileSync } from "node:fs"
import { dirname, join } from "node:path"
import { test } from "node:test"

const root = join(import.meta.dirname, "..", "..")
const tracked = execFileSync("git", ["ls-files", "-co", "--exclude-standard"], {
  cwd: root,
  encoding: "utf8",
}).split("\n").filter((file) => file && existsSync(join(root, file)))

test("every link between the Markdown files points at a file", () => {
  const broken = tracked
    .filter((file) => file.endsWith(".md"))
    .flatMap((page) => {
      const prose = readFileSync(join(root, page), "utf8")
        .replace(/```[\s\S]*?```/g, "")
        .replace(/`[^`]*`/g, "")
      return [...prose.matchAll(/\]\((?![a-z]+:|#)([^)#\s]+)[^)]*\)/g)]
        .filter((match) => !existsSync(join(root, dirname(page), match[1]!)))
        .map((match) => `${page} links to ${match[1]}`)
    })
  assert.deepEqual(broken, [])
})

test("every skill and command names its front matter", () => {
  const skills = tracked.filter((file) => /^\.opencode\/skills\/[^/]+\/SKILL\.md$/.test(file))
  assert.notDeepEqual(skills, [])
  for (const file of skills) {
    const text = readFileSync(join(root, file), "utf8")
    const folder = file.split("/")[2]
    assert.equal(/^name: (.+)$/m.exec(text)?.[1], folder, `${file} name must match its folder`)
    assert.match(text, /^description: .+$/m, `${file} needs a description`)
  }
  const commands = tracked.filter((file) => /^\.opencode\/commands\/[^/]+\.md$/.test(file))
  assert.notDeepEqual(commands, [])
  for (const file of commands) assert.match(readFileSync(join(root, file), "utf8"), /^description: .+$/m, `${file} needs a description`)
})
