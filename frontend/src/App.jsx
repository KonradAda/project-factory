import React, { useCallback, useEffect, useRef, useState } from 'react'
import { api, PHASES } from './api.js'
import { checkUsageAlerts, unlockAudioOnFirstClick } from './alerts.js'
import ProjectView from './ProjectView.jsx'
import FactoryLogo from './FactoryLogo.jsx'
import Settings from './Settings.jsx'

const WINDOW_LABELS = { five_hour: 'Limit 5 h', seven_day: 'Limit 7 dni' }

function fmtLeft(ms) {
  const min = Math.max(1, Math.ceil(ms / 60000))
  const h = Math.floor(min / 60)
  if (h >= 24) return `${Math.floor(h / 24)} d ${h % 24} h`
  return h > 0 ? `${h} h ${min % 60} min` : `${min} min`
}

// godzina resetu; dla odległych terminów z dniem tygodnia ("pt 21:00")
function fmtReset(d) {
  const time = d.toLocaleTimeString('pl-PL', { hour: '2-digit', minute: '2-digit' })
  if (d - Date.now() < 20 * 3600 * 1000) return time
  return `${d.toLocaleDateString('pl-PL', { weekday: 'short' })} ${time}`
}

// cache promptu sesji orkiestratora żyje 1 h od ostatniego wywołania – po wygaśnięciu kolejna wiadomość wczytuje całą historię od nowa
function fmtClock(ms) {
  const s = Math.max(0, Math.floor(ms / 1000))
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
}

function CacheTimers({ data, projects }) {
  // odliczanie na żywo
  const [, setTick] = useState(0)
  useEffect(() => { const id = setInterval(() => setTick((x) => x + 1), 1000); return () => clearInterval(id) }, [])
  const ttl = (data?.cacheTtlSec || 3600) * 1000
  const lead = Math.round((data?.compactLeadSec || 300) / 60)
  // wygasłe sesje nie są pokazywane – nic już nie odliczają (pierwsza wiadomość w takim projekcie wczyta sesję od nowa)
  const list = projects.filter((p) => p.orchSession && p.orchLastAt > 0 && (p.busy || p.orchLastAt * 1000 + ttl > Date.now()))
  return (
    <div className="cache-box">
      <div className="usage-head" title="Cache promptu żyje 1 h od ostatniego wywołania orkiestratora. Po wygaśnięciu następna wiadomość wczytuje całą historię sesji od nowa (pełna cena).">
        <span>Cache orkiestratora (1 h)</span>
      </div>
      {list.length === 0 && <small className="muted">brak aktywnych sesji</small>}
      {list.map((p) => {
        const left = p.orchLastAt * 1000 + ttl - Date.now()
        const k = Math.round((p.orchContextTokens || 0) / 1000)
        const pct = Math.max(0, Math.min(100, (left / ttl) * 100))
        const cls = left <= lead * 60000 ? 'bar-fill over' : left <= 15 * 60000 ? 'bar-fill warn' : 'bar-fill'
        return (
          <div key={p.id} className="cache-row" title={left > 0 ? `Wygaśnie o ${new Date(p.orchLastAt * 1000 + ttl).toLocaleTimeString('pl-PL', { hour: '2-digit', minute: '2-digit' })}` : `Następna wiadomość zapisze do cache ok. ${k} tys. tokenów od nowa`}>
            <div className="usage-head"><span className="cache-name">{p.name}</span><b>{p.busy ? 'w użyciu' : left > 0 ? fmtClock(left) : 'wygasł'}</b></div>
            {left > 0 && !p.busy && <div className="bar"><div className={cls} style={{ width: `${pct}%` }} /></div>}
            <small className="muted">sesja {k} tys. tokenów{left <= 0 && !p.busy ? ' – wczyta się od nowa' : ''}</small>
          </div>
        )
      })}
    </div>
  )
}

function UsageWidget({ data, onRefresh, projects }) {
  const [busy, setBusy] = useState(false)
  const wins = data?.usage?.windows || {}
  const stop = data?.stopPercent || 0
  const keys = ['five_hour'].filter((k) => wins[k])
  const refresh = async () => { setBusy(true); try { await onRefresh() } finally { setTimeout(() => setBusy(false), 8000) } }
  // odświeżanie odliczania co 30 s
  const [, setTick] = useState(0)
  useEffect(() => { const id = setInterval(() => setTick((x) => x + 1), 30000); return () => clearInterval(id) }, [])
  return (
    <div className="usage">
      {keys.length === 0 && <div className="muted">Limity: brak danych</div>}
      {keys.map((k) => {
        const w = wins[k]
        const pct = Math.round(w.utilization * 100)
        const expired = w.resetsAt * 1000 < Date.now()
        const cls = k === 'five_hour' && stop > 0 && stop < 100 && pct >= stop && !expired ? 'bar-fill over' : pct >= 75 ? 'bar-fill warn' : 'bar-fill'
        const reset = new Date(w.resetsAt * 1000)
        return (
          <div key={k} className="usage-row" title={`Odnowienie: ${reset.toLocaleString('pl-PL')}`}>
            <div className="usage-head"><span>{WINDOW_LABELS[k]}</span><b>{expired ? 'odnowiony' : `${pct}%`}</b></div>
            <div className="bar">
              <div className={cls} style={{ width: `${expired ? 0 : Math.min(pct, 100)}%` }} />
              {k === 'five_hour' && stop > 0 && stop < 100 && <div className="bar-mark" style={{ left: `${stop}%` }} title={`próg zatrzymania ${stop}%`} />}
            </div>
            <small className="muted">{expired ? 'nowe okno zacznie się przy następnym wywołaniu' : <>reset za <b>{fmtLeft(w.resetsAt * 1000 - Date.now())}</b> ({fmtReset(reset)})</>}</small>
            {k === 'five_hour' && !expired && (
              <small className="muted next-resets" title="Prognoza przy pracy bez przerwy. Nowe okno 5 h startuje dopiero przy pierwszym użyciu Claude po resecie – jeśli przez jakiś czas nic się nie dzieje, kolejne resety przesuwają się później.">
                dalej (praca ciągła): {[1, 2, 3].map((i) => fmtReset(new Date(w.resetsAt * 1000 + i * 5 * 3600 * 1000))).join(' → ')}
              </small>
            )}
          </div>
        )
      })}
      <CacheTimers data={data} projects={projects || []} />
      <div className="usage-foot">
        <small className="muted">{data?.usage?.updatedAt && !data.usage.updatedAt.startsWith('0001') ? `stan z ${new Date(data.usage.updatedAt).toLocaleTimeString('pl-PL', { hour: '2-digit', minute: '2-digit' })}` : ''}</small>
        <button className="link" disabled={busy} onClick={refresh} title="Krótkie wywołanie haiku, żeby pobrać aktualny stan limitów">{busy ? '…' : '↻'}</button>
      </div>
    </div>
  )
}

const isRepoUrl = (s) => /^(https:\/\/|git@|ssh:\/\/)/.test(s.trim())
const baseName = (s) => s.trim().replace(/^"|"$/g, '').replace(/[\\/]+$/, '').split(/[\\/:]/).pop().replace(/\.git$/, '')

const PROJECT_KINDS = [
  ['', 'Nie wiem – niech orkiestrator zaproponuje'],
  ['web', 'Aplikacja z interfejsem WWW (frontend + backend)'],
  ['api', 'Sam backend / API'],
  ['cli', 'Narzędzie CLI / biblioteka'],
  ['frontend', 'Sam frontend (bez własnego backendu)'],
]

// opcjonalny rodzaj i stack – puste pola zostawiają decyzję wywiadowi
function ProfileFields({ profile, set }) {
  const ui = profile.kind === 'web' || profile.kind === 'frontend'
  const server = profile.kind !== 'frontend'
  return (
    <div className="profile-fields">
      <label>Rodzaj projektu <small className="muted">(opcjonalnie)</small></label>
      <select value={profile.kind} onChange={(e) => set({ kind: e.target.value })}>
        {PROJECT_KINDS.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
      </select>
      {profile.kind && (
        <div className="row profile-stack">
          {ui && (
            <div>
              <label>Frontend</label>
              <input value={profile.frontend} onChange={(e) => set({ frontend: e.target.value })} placeholder="puste = React + TypeScript + Vite" />
            </div>
          )}
          {server && (
            <div>
              <label>Backend / język</label>
              <input value={profile.backend} onChange={(e) => set({ backend: e.target.value })} placeholder="np. Python + FastAPI, Go, Node.js (puste = propozycja)" />
            </div>
          )}
        </div>
      )}
    </div>
  )
}

function NewProject({ onCreated }) {
  const [kind, setKind] = useState('new')
  const [name, setName] = useState('')
  const [idea, setIdea] = useState('')
  const [source, setSource] = useState('')
  const [mode, setMode] = useState('inplace')
  const [profile, setProfile] = useState({ kind: '', frontend: '', backend: '' })
  const setProf = (patch) => setProfile((p) => ({ ...p, ...patch }))
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const repo = isRepoUrl(source)
  const submit = async (e) => {
    e.preventDefault()
    setBusy(true)
    setErr('')
    try {
      const p = kind === 'new'
        ? await api.createProject(name, idea, profile)
        : await api.importProject({ name, source, mode: repo ? '' : mode, goal: idea })
      onCreated(p.id)
    } catch (e) {
      setErr(e.message)
    } finally {
      setBusy(false)
    }
  }
  // nazwa podpowiada się z ostatniego członu ścieżki/adresu, dopóki użytkownik jej nie zmieni
  const onSource = (v) => {
    if (!name.trim() || name === baseName(source)) setName(baseName(v))
    setSource(v)
  }
  return (
    <form className="panel new-project" onSubmit={submit}>
      <h2>Nowy projekt</h2>
      <div className="row">
        <button type="button" className={kind === 'new' ? 'tab active' : 'tab'} onClick={() => setKind('new')}>✨ Od zera</button>
        <button type="button" className={kind === 'import' ? 'tab active' : 'tab'} onClick={() => setKind('import')}>📥 Istniejący projekt</button>
      </div>
      {kind === 'import' && (
        <>
          <label>Skąd – adres repozytorium git albo ścieżka do folderu na dysku</label>
          <input value={source} onChange={(e) => onSource(e.target.value)} placeholder="https://github.com/user/app.git  albo  C:\Projects\moja-app" />
          {source.trim() && (repo
            ? <small className="muted">Repozytorium zostanie sklonowane do workspaces/ (prywatne repo: Git może poprosić o logowanie).</small>
            : (
              <div className="import-mode">
                <label className="row"><input type="radio" checked={mode === 'inplace'} onChange={() => setMode('inplace')} />
                  <span><b>Pracuj w tym folderze</b> <small className="muted">– agenci zmieniają oryginał; Fabryka commituje w jego repo git (utworzy je, jeśli go nie ma)</small></span></label>
                <label className="row"><input type="radio" checked={mode === 'copy'} onChange={() => setMode('copy')} />
                  <span><b>Zrób kopię w workspaces/</b> <small className="muted">– oryginał zostaje nietknięty (bez node_modules, .venv itp.)</small></span></label>
              </div>
            ))}
        </>
      )}
      <label>Nazwa</label>
      <input value={name} onChange={(e) => setName(e.target.value)} placeholder="np. Gym Tracker" />
      <label>{kind === 'new' ? 'Pomysł – opisz swobodnie, co chcesz zbudować' : 'Co chcesz zmienić lub dodać (opcjonalnie – orkiestrator najpierw przeanalizuje kod i zapyta)'}</label>
      <textarea rows={8} value={idea} onChange={(e) => setIdea(e.target.value)}
        placeholder={kind === 'new' ? 'Chcę aplikację do zarządzania postępem na siłowni…' : 'Chcę dodać logowanie użytkowników i poprawić wygląd listy…'} />
      {kind === 'new' && <ProfileFields profile={profile} set={setProf} />}
      {err &&<div className="error">{err}</div>}
      <button className="primary" disabled={busy || !name.trim() || (kind === 'new' ? !idea.trim() : !source.trim())}>
        {busy ? (kind === 'new' ? 'Tworzę…' : 'Importuję…') : (kind === 'new' ? 'Utwórz i rozpocznij wywiad' : 'Importuj i przeanalizuj')}
      </button>
    </form>
  )
}

export default function App() {
  const [projects, setProjects] = useState([])
  const [view, setView] = useState(() => location.hash.slice(1) || 'new')
  const [state, setState] = useState(null)
  const [liveLogs, setLiveLogs] = useState({})
  const [usage, setUsage] = useState(null)
  const [collapsed, setCollapsed] = useState(() => { try { return localStorage.getItem('sidebarCollapsed') === '1' } catch { return false } })
  const toggleSidebar = () => setCollapsed((c) => { try { localStorage.setItem('sidebarCollapsed', c ? '0' : '1') } catch {} return !c })
  const viewRef = useRef(view)
  viewRef.current = view

  const go = (v) => {
    // ponowne kliknięcie otwartego projektu: nic nie czyść (dane i tak by się nie wczytały – widok się nie zmienia)
    if (v === viewRef.current) return
    location.hash = v
    setView(v)
    setState(null)
    setLiveLogs({})
  }

  const loadProjects = useCallback(() => api.projects().then(setProjects).catch(() => {}), [])
  const loadState = useCallback(() => {
    const id = viewRef.current
    if (id === 'new' || id === 'settings') return
    api.project(id).then((d) => {
      if (viewRef.current !== id) return
      const s = d.state
      s.messages = s.messages || []
      s.tasks = s.tasks || []
      s.runs = s.runs || []
      for (const t of s.tasks) {
        t.pipeline = t.pipeline || []
        t.comments = t.comments || []
        t.acceptance = t.acceptance || []
        t.dependsOn = t.dependsOn || []
      }
      setState(d)
    }).catch(() => {})
  }, [])

  useEffect(() => { loadProjects() }, [loadProjects])
  const [toast, setToast] = useState(null)
  useEffect(() => {
    if (!toast) return
    const t = setTimeout(() => setToast(null), 10000)
    return () => clearTimeout(t)
  }, [toast])
  useEffect(() => { unlockAudioOnFirstClick() }, [])
  const loadUsage = useCallback(() => api.usage().then((d) => {
    setUsage(d)
    const hit = checkUsageAlerts(d)
    if (hit.length) setToast(hit[0].text)
  }).catch(() => {}), [])
  useEffect(() => { loadUsage(); const t = setInterval(loadUsage, 60000); return () => clearInterval(t) }, [loadUsage])
  useEffect(() => { loadState() }, [view, loadState])

  // SSE – zmiany stanu i logi na żywo
  useEffect(() => {
    let timer = null
    const es = new EventSource('/api/events')
    es.addEventListener('changed', (e) => {
      const { projectId, deleted } = JSON.parse(e.data)
      if (deleted && projectId === viewRef.current) go('new')
      clearTimeout(timer)
      timer = setTimeout(() => {
        loadProjects()
        if (projectId === viewRef.current) loadState()
      }, 250)
    })
    es.addEventListener('usage', () => loadUsage())
    es.addEventListener('log', (e) => {
      const { projectId, runId, event } = JSON.parse(e.data)
      if (projectId !== viewRef.current) return
      setLiveLogs((l) => ({ ...l, [runId]: [...(l[runId] || []), event].slice(-500) }))
    })
    return () => es.close()
  }, [loadProjects, loadState, loadUsage])

  // czy ktoś pracuje: agenci nad zadaniami albo orkiestrator (czekanie na limit to nie praca)
  const working = projects.some((p) => p.workers?.length > 0 || (p.busy && !p.busy.startsWith('Limit użycia')))
  // ikona karty przeglądarki: pracująca / uśpiona fabryka
  useEffect(() => {
    const link = document.querySelector('link[rel="icon"]')
    if (link) link.href = working ? '/favicon.svg' : '/favicon-idle.svg'
  }, [working])

  return (
    <div className="layout">
      {collapsed ? (
      <aside className="sidebar collapsed">
        <div className="brand-icon" title={working ? 'Agenci pracują' : 'Fabryka śpi'}><FactoryLogo working={working} size={26} /></div>
        <button className="nav icon" onClick={toggleSidebar} title="Rozwiń panel">»</button>
        <button className={view === 'new' ? 'nav icon active' : 'nav icon'} onClick={() => go('new')} title="Nowy projekt">+</button>
        {projects.map((p) => (
          <button key={p.id} className={view === p.id ? 'nav icon active' : 'nav icon'} onClick={() => go(p.id)} title={`${p.name} – ${PHASES[p.phase] || p.phase}`}>
            {(p.name || '?').slice(0, 2)}{p.busy || p.workers?.length ? <span className="icon-dot" /> : null}
          </button>
        ))}
        <div className="spacer" />
        {(() => {
          const w = usage?.usage?.windows?.five_hour
          if (!w) return null
          const expired = w.resetsAt * 1000 < Date.now()
          const pct = expired ? 0 : Math.round(w.utilization * 100)
          const stop = usage?.stopPercent || 0
          const cls = stop > 0 && stop < 100 && pct >= stop ? 'usage-mini over' : pct >= 75 ? 'usage-mini warn' : 'usage-mini'
          return <div className={cls} title={`Limit 5 h: ${pct}% zużyte`}>{pct}%</div>
        })()}
        <button className={view === 'settings' ? 'nav icon active' : 'nav icon'} onClick={() => go('settings')} title="Ustawienia agentów">⚙</button>
      </aside>
      ) : (
      <aside className="sidebar">
        <div className="brand-row">
          <div className="brand" title={working ? 'Agenci pracują' : 'Fabryka śpi – nikt nie pracuje'}><FactoryLogo working={working} /> Fabryka Projektów</div>
          <button className="link collapse-btn" onClick={toggleSidebar} title="Zwiń panel">«</button>
        </div>
        <button className={view === 'new' ? 'nav active' : 'nav'} onClick={() => go('new')}>+ Nowy projekt</button>
        <div className="nav-label">Projekty</div>
        {projects.map((p) => (
          <button key={p.id} className={view === p.id ? 'nav proj active' : 'nav proj'} onClick={() => go(p.id)}>
            <div>{p.name}</div>
            <small className={`phase phase-${p.phase}`}>{PHASES[p.phase] || p.phase}{p.busy || p.workers?.length ? ' · ⚙' : ''}</small>
          </button>
        ))}
        <div className="spacer" />
        <UsageWidget data={usage} onRefresh={api.refreshUsage} projects={projects} />
        <button className={view === 'settings' ? 'nav active' : 'nav'} onClick={() => go('settings')}>⚙ Ustawienia agentów</button>
      </aside>
      )}
      {toast && (
        <div className="toast" role="alert">
          <span>🔔 {toast}</span>
          <button className="link" onClick={() => setToast(null)} title="Zamknij">✕</button>
          <div className="toast-bar" key={toast} />
        </div>
      )}
      <main className="main">
        {view === 'new' && <NewProject onCreated={(id) => { loadProjects(); go(id) }} />}
        {view === 'settings' && <Settings />}
        {view !== 'new' && view !== 'settings' && (state
          ? <ProjectView data={state} liveLogs={liveLogs} reload={loadState} onDeleted={() => { loadProjects(); go('new') }} />
          : <div className="panel">Ładowanie…</div>)}
      </main>
    </div>
  )
}
