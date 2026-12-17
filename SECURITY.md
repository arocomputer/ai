# Security

Use [GitHub private reporting](https://github.com/arocomputer/ai/security/advisories/new)
or email **security@aro.computer**. Include the
package version or commit, runtime, affected protocol, expected behavior and
a minimal reproduction with synthetic data. Never include keys, OAuth callback
URLs, signed or encrypted reasoning, model transcripts or private source.

If a credential was exposed, revoke it with its issuer. Removing a post or
rewriting Git history cannot invalidate a token.

## Trust boundaries

- The application chooses a trusted endpoint and credential. Check models.dev
  metadata against your own allowed destinations before supplying a key.
- A custom fetch implementation can see credentials and content. Treat it as
  trusted application code. Honor the redirect policy and AbortSignal. The client
  bounds serialized requests and decoded responses, including error bodies.
- Provider replies, text deltas and proposed tool arguments are untrusted.
  Wait for a complete turn, check its outcome, validate each argument and
  authorize every operation in the application.
- Applications own ChatGPT registration and token storage. Keep refreshes
  serialized, use a private store and clear tokens on sign-out.
- Use only provider-approved account flows. Keep OpenRouter PKCE attempts
  per user and treat callback URLs, authorization codes, API keys and usage
  details as private. Revoke issued keys at the provider. A catalog result
  does not confer an account entitlement.
- Error messages may contain provider-supplied text. Redact them before logging
  or sharing reports.

For an install from a GitHub snapshot, include the exact commit SHA.
