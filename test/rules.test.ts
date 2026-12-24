// Repository rules: Markdown links resolve, and project skills match their folders.
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import { existsSync, readFileSync } from "node:fs"
import { dirname, join } from "node:path"
import { test } from "node:test"

const root = join(import.meta.dirname, "..")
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

test("every skill names its folder and explicit-only skills tell Codex", () => {
  const skills = tracked.filter((file) => /^\.agents\/skills\/[^/]+\/SKILL\.md$/.test(file))
  for (const file of skills) {
    const text = readFileSync(join(root, file), "utf8")
    const folder = file.split("/")[2]
    const name = /^name: (.+)$/m.exec(text)?.[1]
    assert.equal(name, folder, `${file} name must match its folder`)
    assert.match(text, /^description: .+$/m, `${file} needs a description`)
    if (/^disable-model-invocation: true$/m.test(text)) {
      const policy = join(root, dirname(file), "agents/openai.yaml")
      assert.ok(existsSync(policy), `${file} needs agents/openai.yaml`)
      assert.match(readFileSync(policy, "utf8"), /allow_implicit_invocation: false/)
    }
  }
})
