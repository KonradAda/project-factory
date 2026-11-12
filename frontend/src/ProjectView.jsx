import React, { useState } from 'react'
import { api, PHASES, ROLES, fmtTime, fmtK } from './api.js'
import Chat from './Chat.jsx'
import Board from './Board.jsx'
import Memory from './Memory.jsx'
import Runs, { LiveRuns } from './Runs.jsx'

// Stat – jednolita "pigułka" w pasku nagłówka projektu.
function Stat({ icon, label, children, tone, title, onClick, active }) {
  const cls = `stat${tone ? ' ' + tone : ''}${onClick ? ' clickable' : ''}${active ? ' active' : ''}`
  const body = (
    <>
      {icon && <span className="stat-icon">{icon}</span>}
      {label && <span className="stat-label">{label}</span>}
      {children}
    </>
  )
  return onClick
    ? <button type="button" className={cls} title={title} onClick={onClick}>{body}</button>
    : <span className={cls} title={title}>{body}</span>
}

function Requirements({ project }) {
  const reqs = project.requirements || []
  const toggle = (i) => {
    const next = reqs.map((r, j) => (j === i ? { ...r, done: !r.done } : r))
    api.setRequirements(project.id, next)
  }
  return (
    <div className="reqs-panel">
      {reqs.map((r, i) => (
        <label key={i} className="req">
          <input type="checkbox" checked={!!r.done} onChange={() => toggle(i)} />
          <span className={r.done ? 'muted strike' : ''}>{r.text}{r.how ? <small className="muted"> — {r.how}</small> : null}</span>
        </label>
      ))}
    </div>
  )
}

const TABS = [['chat', '💬 Czat'], ['board', '🗂 Tablica'], ['live', '📡 Na żywo'], ['memory', '🧠 Pamięć'], ['runs', '📜 Historia']]

export default function ProjectView({ data, liveLogs, reload }) {
  const { state } = data
  const p = state.project
  const [tab, setTab] = useState('chat')
  const [err, setErr] = useState('')
  const [showReqs, setShowReqs] = useState(false)
  const act = (fn) => async () => {
    setErr('')
    try { await fn(p.id); reload() } catch (e) { setErr(e.message) }
  }
  const openTasks = state.tasks.filter((t) => t.status !== 'done' && t.status !== 'cancelled').length
  const blocked = state.tasks.filter((t) => t.status === 'blocked').length
  const workers = p.workers || []
  const parallel = Math.max(1, p.maxParallel || 1)
  const setParallel = (n) => act((id) => api.setParallel(id, n))()
  const reqs = p.requirements || []
  const reqsOpen = reqs.filter((r) => !r.done).length
  const liveCount = state.runs.filter((r) => r.status === 'running').length
  const lastEv = (runId) => {
    const log = liveLogs[runId] || []
    const ev = log[log.length - 1]
    return ev ? <span className="muted last-ev"> — {ev.kind}: {(ev.text || '').replace(/\s+/g, ' ').slice(0, 160)}</span> : null
  }
  const activity = [
    ...(p.busy ? [{ key: 'orch', text: p.busy, runId: p.activeRun }] : []),
    ...workers.map((w) => ({ key: w.runId, text: w.text, runId: w.runId, taskId: w.taskId })),
  ]
  const pauseAfter = p.pauseAfterTasks?.length
    ? `${p.pauseAfterTasks.length > 1 ? 'zadań' : 'zadania'} ${p.pauseAfterTasks.map((id) => '#' + id).join(', ')}`
    : 'bieżącego zadania'

  return (
    <div className="project">
      <header className="panel header">
        <div className="hdr-top">
          <h2>{p.name}</h2>
          <span className={`phase phase-${p.phase}`}>{PHASES[p.phase] || p.phase}</span>
        </div>

        <div className="stats">
          <Stat icon="✅" label="zadania" title="ukończone / wszystkie">
            <b>{state.tasks.length - openTasks}/{state.tasks.length}</b>
          </Stat>
          {blocked > 0 && (
            <Stat icon="❓" label="zablokowane" tone="warn" title="Zadania czekające na Twoją decyzję – zobacz Tablicę" onClick={() => setTab('board')}>
              <b>{blocked}</b>
            </Stat>
          )}
          <Stat icon="💲" label="koszt" title="szacunkowy koszt projektu"><b>${p.costUsd.toFixed(2)}</b></Stat>
          <Stat icon="🧠" label="kontekst" title="Rozmiar kontekstu sesji orkiestratora – tyle tokenów jest wysyłane przy każdej wiadomości. Po przekroczeniu limitu sesja odświeża się automatycznie.">
            <b>{fmtK(p.orchContextTokens)}</b>
            {p.orchSession && (
              <button type="button" className="stat-btn" title="Odśwież kontekst – orkiestrator zapisze notatki do docs/ORCHESTRATOR_NOTES.md i zacznie nową, lekką sesję"
                disabled={!!p.busy} onClick={act(api.resetOrchestrator)}>🧹</button>
            )}
          </Stat>
          <Stat icon="🤖" label="agenci" title="Ile zadań agenci realizują naraz. 1 = po kolei w katalogu projektu. Więcej = każde zadanie w osobnym git worktree, scalane do głównej gałęzi po zakończeniu (konflikt wraca do developera).">
            <button type="button" className="stat-btn" disabled={parallel <= 1} onClick={() => setParallel(parallel - 1)}>−</button>
            <b className="stat-num">{parallel}</b>
            <button type="button" className="stat-btn" disabled={parallel >= 6} onClick={() => setParallel(parallel + 1)}>+</button>
          </Stat>
          {reqs.length > 0 && (
            <Stat icon="📋" label="potrzebne od Ciebie" tone={reqsOpen ? 'warn' : 'ok'} active={showReqs}
              title="Rzeczy, które musisz zapewnić (kliknij, aby rozwinąć)" onClick={() => setShowReqs(!showReqs)}>
              <b>{reqs.length - reqsOpen}/{reqs.length}</b>
              <span className="muted">{showReqs ? '▴' : '▾'}</span>
            </Stat>
          )}
          <Stat icon="📁" tone="path" title="katalog projektu">workspaces/{p.workspace}</Stat>
        </div>

        <div className="actions">
          {(p.phase === 'interview' || p.phase === 'review') && (
            <button className={p.readyForSpec && p.phase === 'interview' ? 'primary' : ''} disabled={!!p.busy} onClick={act(api.plan)}>
              {p.phase === 'review' ? '↻ Przegeneruj plan' : '📋 Generuj specyfikację i plan'}
            </button>
          )}
          {p.phase === 'review' && <button className="primary" onClick={act(api.start)}>✔ Zatwierdź i uruchom</button>}
          {(p.phase === 'paused' || (p.phase === 'done' && openTasks > 0)) && <button className="primary" onClick={act(api.start)}>▶ Kontynuuj</button>}
          {p.phase === 'running' && (
            p.pauseRequested
              ? <button className="primary" title="Anuluj – praca pójdzie dalej normalnie" onClick={act(api.pauseAfterTask)}>↩ Nie wstrzymuj po zadaniu</button>
              : <button title="Agenci dokończą zadania w toku (wszystkie etapy + commit/scalenie), nowych nie zaczną – potem realizacja się zatrzyma" onClick={act(api.pauseAfterTask)}>⏯ Wstrzymaj po zadaniu</button>
          )}
          {p.phase === 'running' && <button title="Natychmiast – przerywa pracę agentów w trakcie" onClick={act(api.pause)}>⏸ Wstrzymaj teraz</button>}
        </div>

        {showReqs && reqs.length > 0 && <Requirements project={p} />}

        {(p.pauseReason || (p.phase === 'running' && p.pauseRequested) || (p.phase === 'interview' && p.readyForSpec) || err) && (
          <div className="notes">
            {p.pauseReason && <div className="note">⏸ {p.pauseReason}</div>}
            {p.phase === 'running' && p.pauseRequested && <div className="note">⏯ Realizacja zatrzyma się po zakończeniu {pauseAfter}.</div>}
            {p.phase === 'interview' && p.readyForSpec && <div className="note ok">Orkiestrator uważa, że wie wystarczająco dużo – możesz wygenerować specyfikację i plan (albo dalej doprecyzowywać w czacie).</div>}
            {err && <div className="note err">{err}</div>}
          </div>
        )}

        {activity.length > 0 && (
          <div className="activity">
            {activity.map((a) => (
              <div key={a.key} className="busy">
                {a.taskId && (
                  <button type="button" className="stat-btn skip" title={`Pomiń na razie zadanie #${a.taskId} – agent zostanie zatrzymany, postęp zostaje (przywrócisz je na Tablicy)`}
                    onClick={act((id) => api.holdTask(id, a.taskId, true))}>⏭</button>
                )}
                <span className="spinner" /> {a.text}{a.runId ? lastEv(a.runId) : null}
              </div>
            ))}
          </div>
        )}

        <nav className="tabs">
          {TABS.map(([k, l]) => (
            <button key={k} className={tab === k ? 'tab active' : 'tab'} onClick={() => setTab(k)}>
              {l}
              {k === 'live' && liveCount > 0 && <span className="tab-badge">{liveCount}</span>}
              {k === 'board' && blocked > 0 && <span className="tab-badge warn">{blocked}</span>}
            </button>
          ))}
        </nav>
      </header>

      <div className={`project-body tab-${tab}`}>
        {tab === 'chat' && <Chat state={state} />}
        {tab === 'board' && <Board state={state} liveLogs={liveLogs} />}
        {tab === 'live' && <LiveRuns state={state} liveLogs={liveLogs} />}
        {tab === 'memory' && <Memory projectId={p.id} />}
        {tab === 'runs' && <Runs state={state} liveLogs={liveLogs} />}
      </div>
    </div>
  )
}

export { ROLES, fmtTime }
