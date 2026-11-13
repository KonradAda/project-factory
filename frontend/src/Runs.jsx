import React, { useEffect, useRef, useState } from 'react'
import { api, ROLES, fmtTime, fmtK, fmtTok, tokTotal, tokTitle } from './api.js'

export function LogView({ projectId, runId, live }) {
  const [events, setEvents] = useState([])
  const boxRef = useRef(null)
  useEffect(() => {
    api.runLog(projectId, runId).then(setEvents).catch(() => setEvents([]))
  }, [projectId, runId])
  // dołącz zdarzenia na żywo, których nie ma w pobranym logu
  const lastT = events.length ? events[events.length - 1].t : ''
  const merged = [...events, ...(live || []).filter((e) => e.t > lastT)]
  useEffect(() => {
    const el = boxRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [merged.length])
  return (
    <div className="log" ref={boxRef}>
      {merged.length === 0 && <div className="muted">Brak zdarzeń.</div>}
      {merged.map((e, i) => <LogEvent key={i} e={e} />)}
    </div>
  )
}

// LogEvent – długie wpisy (wyniki narzędzi, długie teksty) zwinięte do jednej linii, klik rozwija.
function LogEvent({ e }) {
  const [open, setOpen] = useState(false)
  const text = e.text || ''
  const long = text.length > 160 || text.includes('\n')
  return (
    <div className={`ev ev-${e.kind}${long ? ' ev-long' : ''}`} onClick={long ? () => setOpen(!open) : undefined}>
      <span className="muted">{new Date(e.t).toLocaleTimeString('pl-PL')}</span> <b>{e.kind}</b>{' '}
      {long && <span className="muted">{open ? '▾' : '▸'} </span>}
      <span className={open || !long ? 'pre' : ''}>{open || !long ? text : text.replace(/\s+/g, ' ').slice(0, 160) + '…'}</span>
    </div>
  )
}

function elapsed(from) {
  const s = Math.max(0, Math.floor((Date.now() - new Date(from).getTime()) / 1000))
  const m = Math.floor(s / 60)
  return m > 0 ? `${m} min ${s % 60} s` : `${s} s`
}

// LiveRuns – karty aktualnie pracujących agentów, domyślnie zwinięte.
export function LiveRuns({ state, liveLogs }) {
  const [open, setOpen] = useState({})
  const [, setTick] = useState(0)
  useEffect(() => { const id = setInterval(() => setTick((x) => x + 1), 5000); return () => clearInterval(id) }, [])
  const running = state.runs.filter((r) => r.status === 'running')
  if (running.length === 0) return <div className="panel muted">Żaden agent teraz nie pracuje.</div>
  const task = (id) => state.tasks.find((t) => t.id === id)
  return (
    <div className="live-list">
      {running.length > 1 && (
        <div className="row">
          <button onClick={() => setOpen(Object.fromEntries(running.map((r) => [r.id, true])))}>Rozwiń wszystkie</button>
          <button onClick={() => setOpen({})}>Zwiń wszystkie</button>
        </div>
      )}
      {running.map((r) => {
        const live = liveLogs[r.id] || []
        const last = live[live.length - 1]
        const t = r.taskId ? task(r.taskId) : null
        const isOpen = !!open[r.id]
        return (
          <div key={r.id} className={`panel live-card${isOpen ? ' open' : ''}`}>
            <div className="live-head" onClick={() => setOpen({ ...open, [r.id]: !isOpen })}>
              <span className="muted">{isOpen ? '▾' : '▸'}</span>
              <span className="spinner" />
              <b>{ROLES[r.role] || r.role}</b>
              <span>{t ? `#${t.id} ${t.title}` : (KINDS[r.kind] || r.kind)}</span>
              <span className="muted">· {r.model} · {elapsed(r.startedAt)}</span>
            </div>
            {!isOpen && last && <div className="muted live-last">{last.kind}: {(last.text || '').replace(/\s+/g, ' ').slice(0, 200)}</div>}
            {isOpen && <LogView projectId={state.project.id} runId={r.id} live={live} />}
          </div>
        )
      })}
    </div>
  )
}

const KINDS = { chat: 'czat', plan: 'plan', task: 'zadanie', escalation: 'eskalacja', wrapup: 'podsumowanie', handoff: 'notatki przed odświeżeniem' }

export default function Runs({ state, liveLogs }) {
  const [open, setOpen] = useState(null)
  const runs = [...state.runs].reverse()
  return (
    <div className="panel">
      {runs.length === 0 && <div className="muted">Brak uruchomień.</div>}
      {runs.map((r) => (
        <div key={r.id} className="run">
          <div className="run-head" onClick={() => setOpen(open === r.id ? null : r.id)}>
            <span className={`status status-${r.status}`}>{r.status}</span>{' '}
            <b>{ROLES[r.role] || r.role}</b> · {KINDS[r.kind] || r.kind}{r.taskId ? ` #${r.taskId}` : ''} · {r.model} · {fmtTime(r.startedAt)} · ${r.costUsd.toFixed(3)}{r.tokens && <span title={tokTitle(r.tokens)}> · {fmtTok(tokTotal(r.tokens))} tok.</span>} · ctx {fmtK(r.contextTokens)}{' '}
            <span className="muted">{r.summary?.slice(0, 140)}</span>
          </div>
          {open === r.id && <LogView projectId={state.project.id} runId={r.id} live={liveLogs[r.id]} />}
        </div>
      ))}
    </div>
  )
}
