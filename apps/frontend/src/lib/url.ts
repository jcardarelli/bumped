// The API stores website/source URLs verbatim and performs no validation,
// so any stored value must be treated as untrusted before it reaches an
// href. Go's html/template neutralized dangerous schemes automatically
// (#ZgotmplZ); React renders attribute values raw, so we enforce the same
// boundary here: only absolute http(s)/mailto URLs (or same-origin relative
// paths) are linkifiable. Anything else — javascript:, data:, vbscript:,
// unparseable strings — returns null and callers render plain text instead.
const ALLOWED_PROTOCOLS = new Set(["http:", "https:", "mailto:"]);

export function safeUrl(raw: string | undefined | null): string | null {
  if (!raw) return null;
  try {
    // Base of location.origin so legitimate relative paths still resolve;
    // dangerous schemes parse fine and are rejected by the allowlist.
    const url = new URL(raw, window.location.origin);
    return ALLOWED_PROTOCOLS.has(url.protocol) ? raw : null;
  } catch {
    return null;
  }
}
