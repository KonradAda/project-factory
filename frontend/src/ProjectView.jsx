import React, { useState } from 'react'
import { api, PHASES, ROLES, fmtTime, fmtK } from './api.js'
import Chat from './Chat.jsx'
import Board from './Board.jsx'
import Memory from './Memory.jsx'
import Runs, { LiveRuns } from './Runs.jsx'
import Publish from './Publish.jsx'
import LaunchSettings from './Launch.jsx'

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

const isAbsPath = (s) => /^([a-zA-Z]:[\\/]|[\\/])/.test(s || '')

function DeleteProject({ project, onClose, onDeleted }) {
  const external = isAbsPath(project.workspace)
  const [code, setCode] = useState(false)
  const [confirm, setConfirm] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const needType = code && !external
  const del = async () => {
    setBusy(true); setErr('')
    try {
      const r = await api.deleteProject(project.id, needType)
      alert(r.message)
      onDeleted()
    } catch (e) { setErr(e.message); setBusy(false) }
  }
  return (
    <div className="del-panel">
      <b>🗑 Usunąć projekt „{project.name}”?</b>
      <div className="muted">Agenci i zadania w tle zostaną zatrzymani. Zniknie: czat, tablica zadań, historia uruchomień i logi,
        worktree zadań równoległych oraz zapisy sesji Claude z tego projektu. Tego nie da się cofnąć.</div>
      {external
        ? <div className="note">Projekt zewnętrzny – kod w <code>{project.workspace}</code> zostanie na miejscu (razem z commitami Fabryki i plikami CLAUDE.md/docs).</div>
        : (
          <label className="row" style={{ margin: 0 }}>
            <input type="checkbox" style={{ width: 'auto' }} checked={code} onChange={(e) => setCode(e.target.checked)} />
            <span>usuń też kod i repozytorium git (<code>workspaces/{project.workspace}</code>) – {project.source ? 'to kopia/klon, oryginał zostaje' : 'to jedyna kopia aplikacji, chyba że jest na GitHubie'}</span>
          </label>
        )}
      {needType && (
        <label className="pub-field">
          <span className="muted">Wpisz nazwę projektu, żeby potwierdzić usunięcie kodu</span>
          <input value={confirm} onChange={(e) => setConfirm(e.target.value)} placeholder={project.name} />
        </label>
      )}
      <div className="row">
        <button className="danger-fill" disabled={busy || (needType && confirm.trim() !== project.name)} onClick={del}>{busy ? 'Usuwam…' : 'Usuń projekt'}</button>
        <button onClick={onClose}>Anuluj</button>
      </div>
      {err && <div className="note err">{err}</div>}
    </div>
  )
}

const TABS = [['chat', '💬 Czat'], ['board', '🗂 Tablica'], ['live', '📡 Na żywo'], ['memory', '🧠 Pamięć'], ['runs', '📜 Historia']]

export default function ProjectView({ data, liveLogs, reload, onDeleted }) {
  const { state } = data
  const p = state.project
  const [tab, setTab] = useState('chat')
  const [err, setErr] = useState('')
  const [showReqs, setShowReqs] = useState(false)
  const [showPub, setShowPub] = useState(false)
  const [showDel, setShowDel] = useState(false)
  const [showLaunch, setShowLaunch] = useState(false)
  const runApp = () => {
    if (!p.runScript) { setShowLaunch(true); return }
    act(api.launch)()
  }
  const stopApp = () => act(api.stopApp)()
  const openApp = () => {
    if (!p.appUrl) { setShowLaunch(true); return }
    window.open(p.appUrl, '_blank', 'noopener')
  }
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
  const wsPath = isAbsPath(p.workspace) ? p.workspace : `workspaces/${p.workspace}`
  const lastEv = (runId) => {
    const log = liveLogs[runId] || []
    const ev = log[log.length - 1]
    return ev ? <span className="muted last-ev"> — {ev.kind}: {(ev.text || '').replace(/\s+/g, ' ').slice(0, 160)}</span> : null
  }
  const activity = [
    ...(p.busy ? [{ key: 'orch', text: p.busy, runId: p.activeRun }] : []),
    ...workers.map((w) => ({ key: w.runId, text: w.text, runId: w.runId, taskId: w.taskId })),
  ]
  const canResume = p.phase === 'paused' || (p.phase === 'done' && openTasks > 0)
  const openList = state.tasks.filter((t) => t.status !== 'done' && t.status !== 'cancelled')
  const heldCount = openList.filter((t) => t.held).length
  const interrupted = openList.filter((t) => t.paused && !t.held).length
  const readyCount = openList.filter((t) => !t.held && t.status !== 'blocked').length
  const plural = (n, one, few, many) => {
    if (n === 1) return one
    const d = n % 10, dd = n % 100
    return d >= 2 && d <= 4 && (dd < 12 || dd > 14) ? few : many
  }
  const pauseAfter = p.pauseAfterTasks?.length
    ? `${p.pauseAfterTasks.length > 1 ? 'zadań' : 'zadania'} ${p.pauseAfterTasks.map((id) => '#' + id).join(', ')}`
    : 'bieżącego zadania'

  return (
    <div className="project">
      <header className="panel header">
        <div className="hdr-top">
          <div className="hdr-title">
            <h2 title={p.name}>{p.name}</h2>
            <span className={`phase phase-${p.phase}`}>{PHASES[p.phase] || p.phase}</span>
            <button type="button" className="hdr-path" onClick={() => navigator.clipboard?.writeText(wsPath)}
              title={`${p.source ? `Katalog projektu (zaimportowany z: ${p.source})` : 'Katalog projektu'}: ${wsPath}\nKliknij, aby skopiować ścieżkę`}>
              📁 {wsPath}
            </button>
          </div>

          <div className="hdr-actions">
            {(p.phase === 'interview' || p.phase === 'review' || p.phase === 'paused' || p.phase === 'running' || (p.phase === 'done' && openTasks > 0)) && (
              <span className="btn-group labeled">
                <span className="grp-label" title="Praca agentów nad zadaniami projektu">🤖 Agenci</span>
                {(p.phase === 'interview' || p.phase === 'review') && (
                  <button className={p.readyForSpec && p.phase === 'interview' ? 'primary' : ''} disabled={!!p.busy} onClick={act(api.plan)}>
                    {p.phase === 'review' ? '↻ Przegeneruj plan' : '📋 Generuj specyfikację i plan'}
                  </button>
                )}
                {p.phase === 'review' && <button className="primary" onClick={act(api.start)}>✔ Zatwierdź i uruchom</button>}
                {canResume && (
                  <button className={`primary${openTasks > 0 ? ' resume-glow' : ''}`} title="Agenci wracają do realizacji otwartych zadań" onClick={act(api.start)}>
                    ▶ Kontynuuj pracę
                    {openTasks > 0 && <span className="btn-count">{openTasks}</span>}
                  </button>
                )}
                {p.phase === 'running' && (p.pauseRequested
                  ? <button title="Anuluj – praca pójdzie dalej normalnie" onClick={act(api.pauseAfterTask)}>↩ Nie wstrzymuj</button>
                  : <button title="Wstrzymaj po zadaniu: agenci dokończą zadania w toku (wszystkie etapy + commit/scalenie), nowych nie zaczną" onClick={act(api.pauseAfterTask)}>⏯ Wstrzymaj po zadaniu</button>)}
                {p.phase === 'running' && (
                  <button title="Wstrzymaj teraz – natychmiast przerywa pracę agentów w trakcie" onClick={act(api.pause)}>⏸ Teraz</button>
                )}
              </span>
            )}
            <span className="btn-group labeled">
              <span className="grp-label" title="Uruchamianie zbudowanej aplikacji (serwer) na Twoim komputerze">🖥 Aplikacja</span>
              {p.appRunning
                ? <button className="app-stop" title="Zatrzymaj aplikację – zamyka okno konsoli razem ze wszystkim, co skrypt uruchomił" onClick={stopApp}>⏹ Zatrzymaj</button>
                : <button title={p.runScript ? `Uruchom ${p.runScript} w nowym oknie konsoli` : 'Ustaw skrypt uruchamiający aplikację'} onClick={runApp}>▶ Uruchom</button>}
              <button title={p.appUrl ? `Otwórz ${p.appUrl} w nowej karcie` : 'Ustaw adres aplikacji'} onClick={openApp}>🌐 Otwórz</button>
              <button className={`icon-btn${showLaunch ? ' on' : ''}`} title="Ustawienia uruchamiania (skrypt i adres)" onClick={() => setShowLaunch(!showLaunch)}>⚙</button>
            </span>
            <button className={p.phase === 'done' && !showPub ? 'primary' : (showPub ? 'on' : '')} title="Wyślij gotową wersję (np. MVP) na GitHub – gałąź główna + opcjonalny tag wersji"
              onClick={() => setShowPub(!showPub)}>🚀 GitHub</button>
            <button className={`danger-ghost icon-btn${showDel ? ' on' : ''}`} title="Usuń projekt z Fabryki" onClick={() => setShowDel(!showDel)}>🗑</button>
          </div>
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
            <Stat icon="📋" label="od Ciebie" tone={reqsOpen ? 'warn' : 'ok'} active={showReqs}
              title="Rzeczy, które musisz zapewnić (kliknij, aby rozwinąć)" onClick={() => setShowReqs(!showReqs)}>
              <b>{reqs.length - reqsOpen}/{reqs.length}</b>
              <span className="muted">{showReqs ? '▴' : '▾'}</span>
            </Stat>
          )}
        </div>

        {showReqs && reqs.length > 0 && <Requirements project={p} />}
        {showDel && <DeleteProject project={p} onClose={() => setShowDel(false)} onDeleted={onDeleted} />}
        {showLaunch && <LaunchSettings project={p} onClose={() => setShowLaunch(false)} onSaved={() => { setShowLaunch(false); reload() }} />}
        {showPub && <Publish project={p} openTasks={openTasks} onClose={() => setShowPub(false)} />}

        {(p.pauseReason || (canResume && openTasks > 0) || (p.phase === 'running' && p.pauseRequested) || (p.phase === 'interview' && p.readyForSpec) || err) && (
          <div className="notes">
            {p.pauseReason && <div className="note">⏸ {p.pauseReason}</div>}
            {canResume && openTasks > 0 && (
              <div className="note resume-note">
                <span className="resume-icon">⏳</span>
                <span>
                  Do dokończenia: <b>{openTasks} {plural(openTasks, 'zadanie', 'zadania', 'zadań')}</b>
                  <span className="muted">
                    {readyCount > 0 && ` · ${readyCount} gotowe do podjęcia`}
                    {interrupted > 0 && ` · ${interrupted} przerwane w trakcie`}
                    {blocked > 0 && ` · ${blocked} czeka na Twoją decyzję`}
                    {heldCount > 0 && ` · ${heldCount} odłożone`}
                  </span>
                </span>
                <span className="resume-actions">
                  <button type="button" onClick={() => setTab('board')}>🗂 Tablica</button>
                  <button type="button" className="primary" onClick={act(api.start)}>▶ Kontynuuj</button>
                </span>
              </div>
            )}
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
