// Redaction engine (spec 4-5). Pure: events in, redacted copies + hit counts
// out. Three layers: secret patterns, sensitive-file tool results, home-path
// PII. Bump RULES_VERSION whenever a rule changes — manifests record it and
// the sync layer (M3) refuses to upload anything redacted by older rules.

export const RULES_VERSION = 1;

const SECRET_PATTERNS = [
  { type: 'private-key', re: /-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----/g },
  { type: 'github-token', re: /\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}\b/g },
  { type: 'github-token', re: /\bgithub_pat_[A-Za-z0-9_]{20,}\b/g },
  { type: 'api-key', re: /\bsk-[A-Za-z0-9_-]{16,}\b/g },
  { type: 'aws-key', re: /\bAKIA[0-9A-Z]{16}\b/g },
  { type: 'slack-token', re: /\bxox[baprs]-[A-Za-z0-9-]{10,}\b/g },
  { type: 'jwt', re: /\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{5,}\b/g },
  { type: 'bearer-token', re: /\bBearer\s+[A-Za-z0-9._~+/-]{16,}\b/g },
];

// Keeps the key name, redacts only the assigned value.
const ASSIGNMENT_RE = /\b([\w-]*(?:password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key))(\s*[=:]\s*)(['"]?)[^\s'"]{6,}\3/gi;

const SENSITIVE_PATH_RE = /(^|\/)\.env(\.[^/]*)?$|credentials|\.pem$|\.key$|id_rsa|id_ed25519/i;

export function redactString(text, homePrefixes, hits) {
  let out = text;
  for (const { type, re } of SECRET_PATTERNS) {
    out = out.replace(re, () => {
      hits[type] = (hits[type] ?? 0) + 1;
      return `[REDACTED:${type}]`;
    });
  }
  out = out.replace(ASSIGNMENT_RE, (_, key, sep) => {
    hits.credential = (hits.credential ?? 0) + 1;
    return `${key}${sep}[REDACTED:credential]`;
  });
  for (const prefix of homePrefixes) {
    while (out.includes(prefix)) {
      hits['home-path'] = (hits['home-path'] ?? 0) + 1;
      out = out.replace(prefix, '~');
    }
  }
  return out;
}

const CREDENTIAL_KEY_RE = /(?:password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key)$/i;

function walk(value, redactFn, hits) {
  if (typeof value === 'string') return redactFn(value);
  if (Array.isArray(value)) return value.map((v) => walk(v, redactFn, hits));
  if (value && typeof value === 'object') {
    const out = {};
    for (const [k, v] of Object.entries(value)) {
      // Keys carry data too (path-keyed maps like trackedFileBackups).
      const key = redactFn(k);
      // A credential-named key hides its value from string-level patterns
      // ({"token": "..."}), so the key itself is the evidence.
      if (CREDENTIAL_KEY_RE.test(k) && typeof v === 'string' && v.length >= 6) {
        hits.credential = (hits.credential ?? 0) + 1;
        out[key] = '[REDACTED:credential]';
        continue;
      }
      out[key] = walk(v, redactFn, hits);
    }
    return out;
  }
  return value;
}

export function walkStrings(value, visit) {
  if (typeof value === 'string') {
    visit(value);
  } else if (Array.isArray(value)) {
    value.forEach((v) => walkStrings(v, visit));
  } else if (value && typeof value === 'object') {
    Object.values(value).forEach((v) => walkStrings(v, visit));
  }
}

function collectSensitiveToolUses(events) {
  const ids = new Set();
  for (const e of events) {
    const content = e?.message?.content;
    if (e.type !== 'assistant' || !Array.isArray(content)) continue;
    for (const block of content) {
      if (block.type !== 'tool_use') continue;
      const path = block.input?.file_path ?? block.input?.notebook_path ?? '';
      if (path && SENSITIVE_PATH_RE.test(path)) ids.add(block.id);
    }
  }
  return ids;
}

// Fully masks tool_result content whose originating tool touched a sensitive
// file — pattern rules can miss unknown secret formats, the source cannot.
function maskSensitiveResults(event, sensitiveIds, hits) {
  const content = event?.message?.content;
  if (event.type !== 'user' || !Array.isArray(content)) return event;
  const masked = content.map((block) => {
    if (block.type !== 'tool_result' || !sensitiveIds.has(block.tool_use_id)) return block;
    hits['sensitive-file'] = (hits['sensitive-file'] ?? 0) + 1;
    return { ...block, content: '[REDACTED:sensitive-file]' };
  });
  return { ...event, message: { ...event.message, content: masked } };
}

export function redactEvents(events, { home = '' } = {}) {
  const hits = {};
  const homePrefixes = home ? [home] : [];
  const sensitiveIds = collectSensitiveToolUses(events);
  const redactFn = (s) => redactString(s, homePrefixes, hits);
  const redacted = events.map((e) => walk(maskSensitiveResults(e, sensitiveIds, hits), redactFn, hits));
  return { events: redacted, hits, rulesVersion: RULES_VERSION };
}

// Audit: detector patterns must find nothing in an already-redacted stream.
// Runs on decoded string values — the same domain the redactor operates on —
// so JSON escape sequences ("\n") cannot masquerade as secret values.
export function auditEvents(events) {
  const residual = {};
  for (const event of events) {
    walkStrings(event, (text) => {
      for (const [type, n] of Object.entries(auditText(text))) {
        residual[type] = (residual[type] ?? 0) + n;
      }
    });
  }
  return residual;
}

export function auditText(text) {
  const residual = {};
  for (const { type, re } of SECRET_PATTERNS) {
    const count = [...text.matchAll(re)].length;
    if (count > 0) residual[type] = (residual[type] ?? 0) + count;
  }
  const assignments = [...text.matchAll(ASSIGNMENT_RE)]
    .filter((m) => !m[0].includes('[REDACTED')).length;
  if (assignments > 0) residual.credential = assignments;
  return residual;
}
