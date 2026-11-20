async function req(method, url, body) {
  const res = await fetch(url, {
    method,
    headers: body !== undefined ? { 'Content-Type': 'application/json' } : undefined,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) throw new Error(data.error || res.statusText)
  return data
}

const p = (id) => `/api/projects/${id}`

export const api = {
  projects: () => req('GET', '/api/projects'),
  createProject: (name, idea, profile) => req('POST', '/api/projects', { name, idea, profile }),
  importProject: (body) => req('POST', '/api/projects/import', body),
  deleteProject: (id, code) => req('DELETE', `${p(id)}${code ? '?code=1' : ''}`),
  project: (id) => req('GET', p(id)),
  chat: (id, text, grill = false, images = []) => req('POST', `${p(id)}/chat`, { text, grill, images }),
  decideProposal: (id, mid, approve) => req('POST', `${p(id)}/messages/${mid}/proposal`, { approve }),
  cancelJob: (id, jid) => req('POST', `${p(id)}/jobs/${jid}/cancel`),
  jobLog: (id, jid) => req('GET', `${p(id)}/jobs/${jid}/log`),
  uploadUrl: (id, name) => `${p(id)}/uploads/${name}`,
  plan: (id) => req('POST', `${p(id)}/plan`),
  start: (id) => req('POST', `${p(id)}/start`),
  pause: (id) => req('POST', `${p(id)}/pause`),
  pauseAfterTask: (id) => req('POST', `${p(id)}/pause-after-task`),
  setParallel: (id, n) => req('PUT', `${p(id)}/parallel`, { n }),
  resetOrchestrator: (id) => req('POST', `${p(id)}/orchestrator/reset`),
  setRequirements: (id, list) => req('PUT', `${p(id)}/requirements`, list),
  addTask: (id, t) => req('POST', `${p(id)}/tasks`, t),
  updateTask: (id, t) => req('PUT', `${p(id)}/tasks/${t.id}`, t),
  deleteTask: (id, tid) => req('DELETE', `${p(id)}/tasks/${tid}`),
  holdTask: (id, tid, held) => req('POST', `${p(id)}/tasks/${tid}/hold`, { held }),
  answer: (id, tid, text) => req('POST', `${p(id)}/tasks/${tid}/answer`, { text }),
  comment: (id, tid, text) => req('POST', `${p(id)}/tasks/${tid}/comment`, { text }),
  runLog: (id, rid) => req('GET', `${p(id)}/runs/${rid}/log`),
  file: (id, name) => req('GET', `${p(id)}/files/${name}`),
  saveFile: (id, name, content) => req('PUT', `${p(id)}/files/${name}`, { content }),
  git: (id) => req('GET', `${p(id)}/git`),
  publishStatus: (id) => req('GET', `${p(id)}/publish`),
  publish: (id, body) => req('POST', `${p(id)}/publish`, body),
  launchInfo: (id) => req('GET', `/api/projects/${id}/launch`),
  saveLaunch: (id, script, url) => req('PUT', `/api/projects/${id}/launch`, { script, url }),
  launch: (id) => req('POST', `/api/projects/${id}/launch`),
  stopApp: (id) => req('POST', `/api/projects/${id}/launch/stop`),
  usage: () => req('GET', '/api/usage'),
  refreshUsage: () => req('POST', '/api/usage/refresh'),
  config: () => req('GET', '/api/config'),
  saveConfig: (config, prompts) => req('PUT', '/api/config', { config, prompts }),
  resetPrompt: (role) => req('POST', `/api/config/reset-prompt/${role}`),
  wakeStatus: () => req('GET', '/api/power/wake'),
  wakeTest: () => req('POST', '/api/power/wake-test'),
}

export const PHASES = {
  interview: 'Wywiad',
  planning: 'Planowanie…',
  review: 'Plan do akceptacji',
  running: 'Realizacja',
  paused: 'Wstrzymany',
  done: 'Zakończony',
}

export const ROLES = {
  user: 'Ty',
  orchestrator: 'Orkiestrator',
  analyst: 'Analityk',
  developer: 'Developer',
  reviewer: 'Code reviewer',
  tester: 'Tester',
  system: 'Fabryka',
}

// liczba tokenów w skrócie: 950, 12k, 1.4M
export const fmtTok = (n) => (!n ? '0' : n >= 1e6 ? `${(n / 1e6).toFixed(n >= 1e7 ? 0 : 1)}M` : n >= 1000 ? `${Math.round(n / 1000)}k` : `${n}`)
export const tokTotal = (t) => (t ? t.input + t.cacheCreate + t.cacheRead + t.output : 0)
export const tokTitle = (t) => t ? `Tokeny razem: ${tokTotal(t).toLocaleString('pl-PL')}
• wejście: ${t.input.toLocaleString('pl-PL')}
• zapis do cache: ${t.cacheCreate.toLocaleString('pl-PL')}
• odczyt z cache: ${t.cacheRead.toLocaleString('pl-PL')}
• wyjście: ${t.output.toLocaleString('pl-PL')}` : ''
// suma tokenów i kosztu dla listy uruchomień
export const sumRuns = (runs) => runs.reduce((a, r) => {
  const t = r.tokens
  if (t) { a.input += t.input; a.cacheCreate += t.cacheCreate; a.cacheRead += t.cacheRead; a.output += t.output }
  a.cost += r.costUsd || 0
  a.runs += 1
  return a
}, { input: 0, cacheCreate: 0, cacheRead: 0, output: 0, cost: 0, runs: 0 })
export const fmtK = (n) => (n ? `${Math.round(n / 1000)}k` : '–')

// termin zadania „nie wcześniej niż” (unix s) <-> <input type="datetime-local"> (czas lokalny)
export const fmtNotBefore = (ts) => {
  const d = new Date(ts * 1000)
  const date = d.toLocaleDateString('pl-PL', { day: '2-digit', month: '2-digit', year: 'numeric' })
  return d.getHours() || d.getMinutes() ? `${date} ${d.toLocaleTimeString('pl-PL', { hour: '2-digit', minute: '2-digit' })}` : date
}
export const toLocalInput = (ts) => {
  if (!ts) return ''
  const d = new Date(ts * 1000)
  const pad = (n) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}
export const fromLocalInput = (v) => (v ? Math.floor(new Date(v).getTime() / 1000) : 0)
export const isScheduled = (t) => t.notBefore > 0 && t.notBefore * 1000 > Date.now() && t.status !== 'done' && t.status !== 'cancelled'

export const fmtTime = (t) => (t ? new Date(t).toLocaleString('pl-PL', { dateStyle: 'short', timeStyle: 'short' }) : '')
