import { createServer } from 'node:http';
import { readFileSync, existsSync } from 'node:fs';
import { join } from 'node:path';
import { readTranscript } from './transcript.js';
import { buildTimeline } from './timeline.js';
import { findInIndex } from './indexer.js';
import { isConfirmed } from './join.js';

export function escapeHtml(text) {
  return String(text)
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;');
}

const CSS = `
  :root { --bg:#0a0e16; --panel:#11151f; --line:#232a38; --gold:#c9a24b; --gold-soft:#8f7434;
          --text:#d8dde6; --soft:#8b95a7; --green:#5fbf77; --amber:#d9a74a; }
  * { box-sizing:border-box; margin:0; }
  body { background:var(--bg); color:var(--text); font:15px/1.65 -apple-system,'Segoe UI',sans-serif; }
  .wrap { max-width:1000px; margin:0 auto; padding:36px 20px 80px; }
  header { border-bottom:1px solid var(--line); padding-bottom:14px; margin-bottom:24px;
           display:flex; align-items:baseline; gap:14px; }
  header a { color:var(--gold); text-decoration:none; font-family:Didot,Georgia,serif;
             font-size:26px; letter-spacing:4px; }
  header span { color:var(--soft); font-size:12.5px; }
  table { border-collapse:collapse; width:100%; font-size:13.5px; background:var(--panel);
          border:1px solid var(--line); border-radius:10px; overflow:hidden; }
  th, td { padding:9px 12px; text-align:left; border-bottom:1px solid var(--line); vertical-align:top; }
  th { color:var(--soft); font-size:11.5px; letter-spacing:1px; text-transform:uppercase; }
  tr:last-child td { border-bottom:none; }
  a { color:var(--text); }
  a:hover { color:var(--gold); }
  .mono { font-family:Menlo,monospace; font-size:12px; }
  .soft { color:var(--soft); }
  .pill { display:inline-block; padding:0 8px; border-radius:99px; font-size:11.5px; font-weight:700; }
  .pill.confirmed { background:#14351f; color:var(--green); }
  .pill.inferred { background:#3d3115; color:var(--amber); }
  .tl { list-style:none; padding:0; }
  .tl li { display:flex; gap:10px; padding:7px 10px; border-radius:8px; }
  .tl li.human { background:var(--panel); border:1px solid var(--line); margin:10px 0 4px; }
  .tl li.commit { color:var(--green); }
  .tl li.tool { color:var(--soft); font-size:13px; }
  .tl .t { color:var(--soft); font-family:Menlo,monospace; font-size:11.5px; padding-top:3px; white-space:nowrap; }
  .tl .m { width:14px; text-align:center; }
  .meta { display:flex; gap:18px; flex-wrap:wrap; margin:14px 0 22px; font-size:13px; color:var(--soft); }
  .meta b { color:var(--text); }
  .toggle { font-size:12.5px; color:var(--soft); margin-bottom:10px; display:inline-block; }
`;

export function page(title, body) {
  return `<!doctype html><html><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${escapeHtml(title)}</title><style>${CSS}</style></head>
<body><div class="wrap">
<header><a href="/">KLEOS</a><span>deeds vanish; the record endures</span></header>
${body}</div></body></html>`;
}

export function renderSessionList(index) {
  const rows = Object.entries(index.sessions ?? {})
    .sort((a, b) => String(b[1].timeRange?.[1] ?? '').localeCompare(String(a[1].timeRange?.[1] ?? '')))
    .map(([id, row]) => `<tr>
      <td><a href="/s/${escapeHtml(id)}"><b>${escapeHtml(row.title ?? '(untitled)')}</b></a><br>
          <span class="mono soft">${escapeHtml(id.slice(0, 8))}</span></td>
      <td class="mono">${escapeHtml(row.repo ?? '—')}<br><span class="soft">${escapeHtml((row.branches ?? []).join(', '))}</span></td>
      <td><span class="pill confirmed">${row.commits ?? 0}</span>
          <span class="pill inferred">${row.inferredCommits ?? 0}?</span></td>
      <td>${row.humanPrompts ?? 0}</td>
      <td class="soft mono">${escapeHtml(String(row.timeRange?.[0] ?? '').slice(0, 16))}<br>→ ${escapeHtml(String(row.timeRange?.[1] ?? '').slice(0, 16))}</td>
    </tr>`).join('\n');
  return page('Kleos — sessions', `
    <table><thead><tr><th>session</th><th>repo</th><th>commits</th><th>prompts</th><th>time</th></tr></thead>
    <tbody>${rows}</tbody></table>`);
}

export function renderTimelinePage(sessionId, manifest, entries, { includeTools }) {
  const items = entries.map((e) => {
    const hhmm = e.time ? e.time.slice(11, 16) : '--:--';
    const marks = { human: '●', assistant: '○', tool: '·', commit: '✓' };
    const text = e.kind === 'commit'
      ? `<a class="mono" href="/c/${escapeHtml(e.text)}">${escapeHtml(e.text.slice(0, 12))}</a>`
      : escapeHtml(e.text);
    return `<li class="${e.kind}"><span class="t">${hhmm}</span><span class="m">${marks[e.kind]}</span><div>${text}</div></li>`;
  }).join('\n');
  const commits = manifest.commits ?? [];
  return page(manifest.title ?? sessionId, `
    <h2>${escapeHtml(manifest.title ?? '(untitled)')}</h2>
    <div class="meta">
      <span>repo <b class="mono">${escapeHtml(manifest.repo?.canonicalId ?? '—')}</b></span>
      <span>branches <b class="mono">${escapeHtml((manifest.branches ?? []).join(', '))}</b></span>
      <span>tokens <b>${((manifest.usage?.inputTokens ?? 0) / 1000).toFixed(0)}k in / ${((manifest.usage?.outputTokens ?? 0) / 1000).toFixed(0)}k out</b></span>
      <span>commits <b>${commits.filter(isConfirmed).length} + ${commits.filter((c) => !isConfirmed(c)).length}?</b></span>
    </div>
    <a class="toggle" href="?tools=${includeTools ? '' : '1'}">${includeTools ? 'hide' : 'show'} tool calls</a>
    <ul class="tl">${items}</ul>`);
}

export function renderCommitPage(query, found, index) {
  const blocks = found.shas.map((sha, i) => {
    const grade = found.confirmed[i] ? 'confirmed' : 'inferred';
    const sessions = (index.commits[sha].sessions ?? []).map((id) => {
      const row = index.sessions[id] ?? {};
      return `<tr><td><a href="/s/${escapeHtml(id)}"><b>${escapeHtml(row.title ?? id)}</b></a><br>
        <span class="soft">prompts ${row.humanPrompts ?? '?'} · ${escapeHtml(String(row.timeRange?.[0] ?? '').slice(0, 10))}</span></td>
        <td><span class="pill ${grade}">${grade}</span></td></tr>`;
    }).join('\n');
    return `<h2 class="mono">${escapeHtml(sha.slice(0, 12))}
      <span class="soft">${escapeHtml(index.commits[sha].repo ?? '')}</span></h2>
    <p class="soft">this commit was produced by:</p>
    <table><tbody>${sessions}</tbody></table>`;
  }).join('<br>');
  return page(`commit ${query}`, blocks);
}

export function createViewer({ archiveRoot }) {
  const loadIndex = () => JSON.parse(readFileSync(join(archiveRoot, 'index.json'), 'utf8'));
  return createServer(async (req, res) => {
    const url = new URL(req.url, 'http://localhost');
    const send = (status, html) => {
      res.writeHead(status, { 'content-type': 'text/html; charset=utf-8' });
      res.end(html);
    };
    try {
      if (url.pathname === '/') return send(200, renderSessionList(loadIndex()));
      const [, route, param] = url.pathname.split('/');
      if (route === 's' && param) {
        const manifestPath = join(archiveRoot, 'sessions', param, 'manifest.json');
        if (!existsSync(manifestPath)) return send(404, page('not found', '<p>unknown session</p>'));
        const manifest = JSON.parse(readFileSync(manifestPath, 'utf8'));
        if (!manifest.source?.path || !existsSync(manifest.source.path)) {
          return send(404, page('unavailable', '<p>original transcript is not on this machine</p>'));
        }
        const includeTools = url.searchParams.get('tools') === '1';
        const { events } = await readTranscript(manifest.source.path);
        return send(200, renderTimelinePage(param, manifest, buildTimeline(events, { includeTools }), { includeTools }));
      }
      if (route === 'c' && param) {
        const index = loadIndex();
        const found = findInIndex(index, param);
        if (found.kind !== 'commit') return send(404, page('not found', '<p>unknown commit</p>'));
        return send(200, renderCommitPage(param, found, index));
      }
      return send(404, page('not found', '<p>404</p>'));
    } catch (err) {
      return send(500, page('error', `<p class="soft">${escapeHtml(err.message)}</p>`));
    }
  });
}
