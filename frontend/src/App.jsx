import React, { useCallback, useEffect, useRef, useState } from 'react'
import { api, PHASES } from './api.js'
import { checkUsageAlerts, unlockAudioOnFirstClick } from './alerts.js'
import ProjectView from './ProjectView.jsx'
import Settings from './Settings.jsx'

const WINDOW_LABELS = { five_hour: 'Limit 5 h', seven_day: 'Limit 7 dni' }

function fmtLeft(ms) {
  const min = Math.max(1, Math.ceil(ms / 60000))
  const h = Math.floor(min / 60)
  return h > 0 ? `${h} h ${min % 60} min` : `${min} min`
}

function UsageWidget({ data, onRefresh }) {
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
            <small className="muted">{expired ? 'nowe okno zacznie się przy następnym wywołaniu' : <>reset za <b>{fmtLeft(w.resetsAt * 1000 - Date.now())}</b> ({reset.toLocaleTimeString('pl-PL', { hour: '2-digit', minute: '2-digit' })})</>}</small>
          </div>
        )
      })}
      <div className="usage-foot">
        <small className="muted">{data?.usage?.updatedAt && !data.usage.updatedAt.startsWith('0001') ? `stan z ${new Date(data.usage.updatedAt).toLocaleTimeString('pl-PL', { hour: '2-digit', minute: '2-digit' })}` : ''}</small>
        <button className="link" disabled={busy} onClick={refresh} title="Krótkie wywołanie haiku, żeby pobrać aktualny stan limitów">{busy ? '…' : '↻'}</button>
      </div>
    </div>
  )
}

function NewProject({ onCreated }) {
  const [name, setName] = useState('')
  const [idea, setIdea] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const submit = async (e) => {
    e.preventDefault()
    setBusy(true)
    setErr('')
    try {
      const p = await api.createProject(name, idea)
      onCreated(p.id)
    } catch (e) {
      setErr(e.message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <form className="panel new-project" onSubmit={submit}>
      <h2>Nowy projekt</h2>
      <label>Nazwa</label>
      <input value={name} onChange={(e) => setName(e.target.value)} placeholder="np. Gym Tracker" />
      <label>Pomysł – opisz swobodnie, co chcesz zbudować</label>
      <textarea rows={8} value={idea} onChange={(e) => setIdea(e.target.value)}
        placeholder="Chcę aplikację do zarządzania postępem na siłowni…" />
      {err && <div className="error">{err}</div>}
      <button className="primary" disabled={busy || !name.trim() || !idea.trim()}>
        {busy ? 'Tworzę…' : 'Utwórz i rozpocznij wywiad'}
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
      const { projectId } = JSON.parse(e.data)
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

  return (
    <div className="layout">
      {collapsed ? (
      <aside className="sidebar collapsed">
        <button className="nav icon" onClick={toggleSidebar} title="Rozwiń panel">»</button>
        <button className={view === 'new' ? 'nav icon active' : 'nav icon'} onClick={() => go('new')} title="Nowy projekt">+</button>
        {projects.map((p) => (
          <button key={p.id} className={view === p.id ? 'nav icon active' : 'nav icon'} onClick={() => go(p.id)} title={`${p.name} – ${PHASES[p.phase] || p.phase}`}>
            {(p.name || '?').slice(0, 2)}{p.busy || p.workers?.length ? <span className="icon-dot" /> : null}
          </button>
        ))}
        <div className="spacer" />
        <button className={view === 'settings' ? 'nav icon active' : 'nav icon'} onClick={() => go('settings')} title="Ustawienia agentów">⚙</button>
      </aside>
      ) : (
      <aside className="sidebar">
        <div className="brand-row">
          <div className="brand">🏭 Fabryka Projektów</div>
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
        <UsageWidget data={usage} onRefresh={api.refreshUsage} />
        <button className={view === 'settings' ? 'nav active' : 'nav'} onClick={() => go('settings')}>⚙ Ustawienia agentów</button>
      </aside>
      )}
      {toast && (
        <div className="toast" role="alert">
          <span>🔔 {toast}</span>
          <button className="link" onClick={() => setToast(null)} title="Zamknij">✕</button>
        </div>
      )}
      <main className="main">
        {view === 'new' && <NewProject onCreated={(id) => { loadProjects(); go(id) }} />}
        {view === 'settings' && <Settings />}
        {view !== 'new' && view !== 'settings' && (state
          ? <ProjectView data={state} liveLogs={liveLogs} reload={loadState} />
          : <div className="panel">Ładowanie…</div>)}
      </main>
    </div>
  )
}
