import React, { useEffect, useState } from 'react'
import { api, ROLES, fmtTime, fmtTok, tokTotal, tokTitle, sumRuns, fmtNotBefore, toLocalInput, fromLocalInput, isScheduled } from './api.js'
import Markdown from './Markdown.jsx'
import { LogView } from './Runs.jsx'

const COLUMNS = [
  ['todo', 'Do zrobienia'],
  ['in_progress', 'W trakcie'],
  ['review', 'Code review'],
  ['testing', 'Testy'],
  ['blocked', 'Zablokowane'],
  ['done', 'Gotowe'],
]

const STATUS = { todo: 'Do zrobienia', in_progress: 'W trakcie', review: 'Code review', testing: 'Testy', blocked: 'Zablokowane', done: 'Gotowe', cancelled: 'Anulowane' }
const ROLE_ICON = { user: '🙂', orchestrator: '🧭', analyst: '🔎', developer: '💻', reviewer: '🧐', tester: '🧪', system: '🏭' }
const STAGE_LABEL = { developer: 'Developer', reviewer: 'Review', tester: 'Testy', analyst: 'Analiza' }

// etapy zadania jako kroki: zrobione ✓, bieżący podświetlony, kolejne wyszarzone
function Stepper({ pipeline, stage, done }) {
  return (
    <span className="stepper">
      {pipeline.map((r, i) => {
        const st = done || i < stage ? 'done' : i === stage ? 'current' : 'next'
        return (
          <span key={i} className={`step step-${st}`}>
            {i > 0 && <span className="step-line" />}
            <span className="step-dot">{st === 'done' ? '✓' : i + 1}</span>
            <span className="step-name">{STAGE_LABEL[r] || r}</span>
          </span>
        )
      })}
    </span>
  )
}

// jeden wpis historii: awatar roli, nagłówek, treść (długie wpisy zwinięte)
function HistoryEntry({ c, run }) {
  const long = (c.text || '').length > 700
  const [expanded, setExpanded] = useState(false)
  return (
    <li className={`tl-item tl-${c.author}`}>
      <span className="tl-avatar" title={ROLES[c.author] || c.author}>{ROLE_ICON[c.author] || '•'}</span>
      <div className="tl-card">
        <div className="tl-head">
          <b>{ROLES[c.author] || c.author}</b>
          <span className="muted">{fmtTime(c.time)}</span>
          <RunTokens run={run} />
        </div>
        <div className={long && !expanded ? 'tl-body clamped' : 'tl-body'}>
          <Markdown text={c.text} className="tm-text" />
        </div>
        {long && <button className="link tl-more" onClick={() => setExpanded(!expanded)}>{expanded ? 'Zwiń ▲' : 'Pokaż całość ▼'}</button>}
      </div>
    </li>
  )
}

// uruchomienie, które dodało wpis w historii: wprost (runId) albo – dla starszych wpisów –
// uruchomienie tej samej roli zakończone najbliżej przed wpisem (do 2 min)
function commentRun(c, taskRuns) {
  if (c.runId) return taskRuns.find((r) => r.id === c.runId)
  if (!ROLES[c.author] || c.author === 'user' || c.author === 'system') return null
  const ct = new Date(c.time).getTime()
  let best = null
  for (const r of taskRuns) {
    if (r.role !== c.author || !r.endedAt) continue
    const d = ct - new Date(r.endedAt).getTime()
    if (d >= -5000 && d <= 120000 && (!best || d < best.d)) best = { r, d }
  }
  return best?.r || null
}

function RunTokens({ run }) {
  if (!run?.tokens && !run?.costUsd) return null
  return (
    <span className="tok" title={tokTitle(run.tokens)}>
      {run.tokens ? `${fmtTok(tokTotal(run.tokens))} tok.` : ''}{run.costUsd ? ` · $${run.costUsd.toFixed(2)}` : ''}
    </span>
  )
}

// podsumowanie zużycia na zadanie z podziałem na agentów (role)
function TaskUsage({ runs }) {
  if (runs.length === 0) return null
  const roles = [...new Set(runs.map((r) => r.role))]
  const rows = roles.map((role) => [role, sumRuns(runs.filter((r) => r.role === role))])
  const all = sumRuns(runs)
  const missing = runs.some((r) => !r.tokens)
  const cells = (s) => (<>
    <td>{s.runs}</td>
    <td title="wejście + zapis do cache">{fmtTok(s.input + s.cacheCreate)}</td>
    <td title="odczyt z cache (tani, ok. 10% ceny wejścia)">{fmtTok(s.cacheRead)}</td>
    <td>{fmtTok(s.output)}</td>
    <td title={tokTitle(s)}><b>{fmtTok(tokTotal(s))}</b></td>
    <td>${s.cost.toFixed(2)}</td>
  </>)
  return (
    <>
      <div className="tm-label">Zużycie tokenów</div>
      <table className="usage-table">
        <thead><tr><th>Agent</th><th>Uruch.</th><th>Wejście</th><th>Cache (odczyt)</th><th>Wyjście</th><th>Razem</th><th>Koszt</th></tr></thead>
        <tbody>
          {rows.map(([role, s]) => <tr key={role}><td>{ROLES[role] || role}</td>{cells(s)}</tr>)}
          {rows.length > 1 && <tr className="total"><td>Suma</td>{cells(all)}</tr>}
        </tbody>
      </table>
      {missing && <small className="muted">Starsze uruchomienia (sprzed tej wersji) nie mają zapisanych tokenów – liczony jest tylko ich koszt.</small>}
    </>
  )
}

// krótkie nazwy etapów na kartach tablicy
const STAGE_LABELS = { developer: 'Dev', reviewer: 'Review', tester: 'Testy', analyst: 'Analiza' }

function TaskCard({ t, onOpen, active, tokens }) {
  return (
    <div className={`card card-st-${t.status} ${active ? 'card-active' : ''} ${!active && t.paused && !t.held && t.status !== 'done' ? 'card-paused' : ''} ${t.held ? 'card-held' : ''}`} onClick={() => onOpen(t.id)}>
      <div className="card-head">
        <span className="tag task-id">#{t.id}</span>
        <span className="card-meta">
          {tokens > 0 && <span className="tok-count" title="Tokeny zużyte na to zadanie (wszyscy agenci)">{fmtTok(tokens)}</span>}
          {active && <span className="spinner" />}
        </span>
      </div>
      {(t.attempts > 0 || t.mode === 'worktree' || t.held || isScheduled(t) || t.conflicts?.length > 0 || (!active && t.paused && t.status !== 'done')) && (
        <div className="card-badges">
          {isScheduled(t) && <span className="tag sched" title={'Zaplanowane – agenci wezmą je dopiero od ' + fmtNotBefore(t.notBefore)}>⏰ od {fmtNotBefore(t.notBefore)}</span>}
          {t.attempts > 0 && <span className="tag warn" title="nieudane próby (poprawki po review/testach)">↺ {t.attempts}</span>}
          {t.mode === 'worktree' && <span className="tag" title={t.worktree ? 'Osobny git worktree: ' + t.branch : 'Osobny git worktree (po scaleniu usunięty)'}>⑂ worktree</span>}
          {t.conflicts?.length > 0 && <span className="tag conflict" title={'Konflikt scalania – developer pogodzi zmiany:\n' + t.conflicts.join('\n')}>⚠ konflikt ({t.conflicts.length})</span>}
          {t.held && <span className="tag held" title="Pominięte na razie – agenci go nie biorą, dopóki go nie przywrócisz">⏭ odłożone</span>}
          {!active && !t.held && t.paused && t.status !== 'done' && <span className="tag paused" title="Etap przerwany pauzą/restartem – po wznowieniu agent go dokończy">zatrzymane</span>}
        </div>
      )}
      <div className={t.status === 'cancelled' ? 'card-title strike muted' : 'card-title'}>{t.title}</div>
      <div className="card-stages">
        {t.pipeline.map((r, i) => {
          const done = t.status === 'done' || i < t.stage
          const cur = !done && i === t.stage && t.status !== 'todo' && t.status !== 'cancelled'
          const cls = cur ? (active ? 'stage now' : 'stage current') : done ? 'stage done' : 'stage'
          return <span key={i} className={cls} title={cur && active ? 'pracuje teraz' : done ? 'zakończone' : ''}>{done ? '✓ ' : ''}{STAGE_LABELS[r] || ROLES[r] || r}</span>
        })}
      </div>
    </div>
  )
}

function TaskModal({ project, task, runs, liveLogs, onClose }) {
  const [edit, setEdit] = useState(null)
  const [answer, setAnswer] = useState('')
  const [comment, setComment] = useState('')
  const [openRun, setOpenRun] = useState(null)
  const [tab, setTab] = useState('details')
  const [err, setErr] = useState('')
  const pid = project.id
  const wrap = (fn) => async (...a) => { setErr(''); try { await fn(...a) } catch (e) { setErr(e.message) } }

  const save = wrap(async () => {
    await api.updateTask(pid, { ...task, ...edit, acceptance: edit.acceptanceText.split('\n').map((s) => s.trim()).filter(Boolean), notBefore: fromLocalInput(edit.notBeforeText) })
    setEdit(null)
  })
  const setStatus = (status) => wrap(async () => api.updateTask(pid, { ...task, status }))()
  const taskRuns = runs.filter((r) => r.taskId === task.id)

  // Esc zamyka okno zadania (w trybie edycji najpierw anuluje edycję)
  useEffect(() => {
    const onKey = (e) => {
      if (e.key !== 'Escape') return
      if (edit) setEdit(null)
      else onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [edit, onClose])

  const comments = task.comments || []
  const editBtn = () => setEdit({ ...task, acceptanceText: (task.acceptance || []).join('\n'), depsText: (task.dependsOn || []).join(', '), notBeforeText: toLocalInput(task.notBefore) })
  const open = task.status !== 'done' && task.status !== 'cancelled'
  const tabs = [['details', 'Szczegóły'], ['history', 'Historia', comments.length], ['runs', 'Uruchomienia i tokeny', taskRuns.length]]
  const sendComment = wrap(async () => { await api.comment(pid, task.id, comment); setComment('') })

  return (
    <div className="modal-bg" onClick={onClose}>
      <div className="modal task-modal" onClick={(e) => e.stopPropagation()}>
        <header className="tm-header">
          <div className="tm-title-row">
            <span className="tm-id">#{task.id}</span>
            <h3 className={task.status === 'cancelled' ? 'strike' : ''}>{task.title}</h3>
            <button className="tm-close" onClick={onClose} title="Zamknij (Esc)">✕</button>
          </div>
          <div className="tm-meta">
            <span className={`chip st-${task.status}`}>{STATUS[task.status] || task.status}</span>
            <span className="chip">{ROLE_ICON[task.role]} {ROLES[task.role]}</span>
            {task.held && <span className="chip">⏭ odłożone</span>}
            {task.notBefore > 0 && open && <span className="chip" title="Agenci wezmą zadanie dopiero od tego terminu">⏰ od {fmtNotBefore(task.notBefore)}</span>}
            {task.attempts > 0 && <span className="chip warn" title="nieudane próby">↺ poprawki: {task.attempts}</span>}
            {task.dependsOn?.length > 0 && <span className="chip" title="Zależy od zadań">⛓ {task.dependsOn.map((d) => '#' + d).join(', ')}</span>}
          </div>
          <div className="tm-steps">
            <Stepper pipeline={task.pipeline} stage={task.stage} done={task.status === 'done'} />
          </div>
          {!edit && (
            <div className="tm-actions">
              <button onClick={editBtn}>✎ Edytuj</button>
              {open && (task.held
                ? <button className="primary" title="Agenci znowu będą realizować to zadanie (od miejsca, w którym skończyli)" onClick={wrap(() => api.holdTask(pid, task.id, false))}>↩ Przywróć</button>
                : <button title="Odłóż zadanie: jeśli agent nad nim pracuje, zostanie zatrzymany; postęp zostaje, możesz je później przywrócić" onClick={wrap(() => api.holdTask(pid, task.id, true))}>⏭ Pomiń na razie</button>)}
              <button onClick={() => setStatus('todo')}>↺ Od nowa</button>
              {task.status !== 'done' && <button onClick={() => setStatus('done')}>✔ Oznacz jako gotowe</button>}
              {open && <button onClick={() => setStatus('cancelled')}>⦸ Anuluj zadanie</button>}
              <span className="spacer" />
              <button className="danger" onClick={wrap(async () => { if (confirm('Usunąć zadanie?')) { await api.deleteTask(pid, task.id); onClose() } })}>🗑 Usuń</button>
            </div>
          )}
          <nav className="tm-tabs">
            {tabs.map(([k, label, n]) => (
              <button key={k} className={tab === k ? 'tm-tab active' : 'tm-tab'} onClick={() => setTab(k)}>
                {label}{n > 0 && <span className="tm-count">{n}</span>}
              </button>
            ))}
          </nav>
        </header>

        <div className="tm-body">
          {err && <div className="error">{err}</div>}

          {task.status === 'blocked' && (
            <section className="tm-card tm-question">
              <div className="tm-label">❓ Agent czeka na Twoją decyzję</div>
              <Markdown text={task.question} className="tm-text" />
              <textarea rows={3} value={answer} onChange={(e) => setAnswer(e.target.value)} placeholder="Twoja odpowiedź / decyzja…" />
              <div><button className="primary" disabled={!answer.trim()} onClick={wrap(async () => { await api.answer(pid, task.id, answer); setAnswer('') })}>Odpowiedz i odblokuj</button></div>
            </section>
          )}

          {tab === 'details' && (edit ? (
            <div className="form tm-card">
              <label>Tytuł</label>
              <input value={edit.title} onChange={(e) => setEdit({ ...edit, title: e.target.value })} />
              <label>Rola</label>
              <select value={edit.role} onChange={(e) => setEdit({ ...edit, role: e.target.value })}>
                <option value="developer">Developer (→ review → testy)</option>
                <option value="analyst">Analityk</option>
                <option value="tester">Tester</option>
              </select>
              <label>Opis</label>
              <textarea rows={10} value={edit.description} onChange={(e) => setEdit({ ...edit, description: e.target.value })} />
              <label>Kryteria akceptacji (jedno na linię)</label>
              <textarea rows={6} value={edit.acceptanceText} onChange={(e) => setEdit({ ...edit, acceptanceText: e.target.value })} />
              <label>Zależy od (numery zadań, po przecinku)</label>
              <input value={edit.depsText} onChange={(e) => setEdit({ ...edit, depsText: e.target.value, dependsOn: e.target.value.split(',').map((x) => parseInt(x.replace('#', ''))).filter((n) => !isNaN(n)) })} />
              <label>Nie wcześniej niż (puste = od razu)</label>
              <input type="datetime-local" value={edit.notBeforeText} onChange={(e) => setEdit({ ...edit, notBeforeText: e.target.value })} />
              <div className="row">
                <button className="primary" onClick={save}>Zapisz</button>
                <button onClick={() => setEdit(null)}>Anuluj</button>
              </div>
            </div>
          ) : (
            <>
              <section className="tm-section">
                <div className="tm-label">Opis</div>
                <Markdown text={task.description} className="tm-text" />
              </section>
              {task.acceptance?.length > 0 && (
                <section className="tm-section">
                  <div className="tm-label">Kryteria akceptacji <span className="tm-label-n">{task.acceptance.length}</span></div>
                  <ul className="tm-checklist">
                    {task.acceptance.map((a, i) => (
                      <li key={i} className={task.status === 'done' ? 'met' : ''}>
                        <span className="tm-check">{task.status === 'done' ? '✓' : ''}</span>
                        <Markdown text={a} className="tm-text" />
                      </li>
                    ))}
                  </ul>
                </section>
              )}
            </>
          ))}

          {tab === 'history' && (
            <>
              {comments.length === 0 && <div className="muted tm-empty">Brak wpisów.</div>}
              <ol className="timeline">
                {comments.map((c, i) => <HistoryEntry key={i} c={c} run={commentRun(c, taskRuns)} />)}
              </ol>
              <div className="tm-composer">
                <textarea rows={2} value={comment} onChange={(e) => setComment(e.target.value)}
                  onKeyDown={(e) => { if (e.key === 'Enter' && (e.ctrlKey || e.metaKey) && comment.trim()) sendComment() }}
                  placeholder="Dodaj uwagę dla agentów – zobaczą ją w kolejnym etapie (Ctrl+Enter wysyła)…" />
                <button className="primary" disabled={!comment.trim()} onClick={sendComment}>Dodaj</button>
              </div>
            </>
          )}

          {tab === 'runs' && (
            <>
              <TaskUsage runs={taskRuns} />
              <div className="tm-label" style={{ marginTop: 20 }}>Uruchomienia agentów</div>
              {taskRuns.length === 0 && <div className="muted tm-empty">Brak.</div>}
              {taskRuns.map((r) => (
                <div key={r.id} className="run">
                  <div className="run-head" onClick={() => setOpenRun(openRun === r.id ? null : r.id)}>
                    <span className={`status status-${r.status}`}>{r.status}</span> <b>{ROLES[r.role]}</b> <span className="muted">({r.model}) · {fmtTime(r.startedAt)}</span> · ${r.costUsd.toFixed(3)}{r.tokens && <span title={tokTitle(r.tokens)}> · {fmtTok(tokTotal(r.tokens))} tok.</span>} <span className="muted">{r.summary?.slice(0, 120)}</span>
                  </div>
                  {openRun === r.id && <LogView projectId={pid} runId={r.id} live={liveLogs[r.id]} />}
                </div>
              ))}
            </>
          )}
        </div>
      </div>
    </div>
  )
}

function NewTaskForm({ pid, onDone }) {
  const [t, setT] = useState({ title: '', description: '', role: 'developer', acc: '', notBefore: '' })
  const [err, setErr] = useState('')
  const submit = async () => {
    try {
      await api.addTask(pid, { title: t.title, description: t.description, role: t.role, acceptance: t.acc.split('\n').map((s) => s.trim()).filter(Boolean), notBefore: fromLocalInput(t.notBefore) })
      onDone()
    } catch (e) { setErr(e.message) }
  }
  return (
    <div className="panel form">
      <h4>Nowe zadanie</h4>
      <input placeholder="Tytuł" value={t.title} onChange={(e) => setT({ ...t, title: e.target.value })} />
      <select value={t.role} onChange={(e) => setT({ ...t, role: e.target.value })}>
        <option value="developer">Developer</option><option value="analyst">Analityk</option><option value="tester">Tester</option>
      </select>
      <textarea rows={4} placeholder="Opis" value={t.description} onChange={(e) => setT({ ...t, description: e.target.value })} />
      <textarea rows={3} placeholder="Kryteria akceptacji (jedno na linię)" value={t.acc} onChange={(e) => setT({ ...t, acc: e.target.value })} />
      <label className="muted small">Nie wcześniej niż (opcjonalnie – agenci wezmą zadanie dopiero od tego terminu)</label>
      <input type="datetime-local" value={t.notBefore} onChange={(e) => setT({ ...t, notBefore: e.target.value })} />
      {err && <div className="error">{err}</div>}
      <div className="row"><button className="primary" disabled={!t.title.trim()} onClick={submit}>Dodaj</button><button onClick={onDone}>Anuluj</button></div>
    </div>
  )
}

export default function Board({ state, liveLogs }) {
  const [open, setOpen] = useState(null)
  const [adding, setAdding] = useState(false)
  const [planOpen, setPlanOpen] = useState(() => {
    try { return localStorage.getItem('board.planOpen') === '1' } catch { return false }
  })
  const togglePlan = () => {
    const next = !planOpen
    setPlanOpen(next)
    try { localStorage.setItem('board.planOpen', next ? '1' : '0') } catch { /* brak storage */ }
  }
  const p = state.project
  const activeTasks = new Set((p.workers || []).map((w) => w.taskId))
  const task = state.tasks.find((t) => t.id === open)
  const taskTokens = {}
  for (const r of state.runs) if (r.taskId && r.tokens) taskTokens[r.taskId] = (taskTokens[r.taskId] || 0) + tokTotal(r.tokens)
  const byCol = (c) => state.tasks.filter((t) => (c === 'done' ? t.status === 'done' || t.status === 'cancelled' : t.status === c))

  return (
    <div className="board-wrap">
      <div className="board-bar">
        <button className={adding ? 'on' : ''} onClick={() => setAdding(!adding)}>+ Dodaj zadanie</button>
        {p.planSummary && (
          <button type="button" className={`plan-toggle${planOpen ? ' on' : ''}`} onClick={togglePlan}
            title={planOpen ? 'Zwiń plan' : 'Rozwiń plan'}>
            <span className="plan-caret">{planOpen ? '▾' : '▸'}</span>
            <b>Plan</b>
            {!planOpen && <span className="plan-peek">{p.planSummary.replace(/\s+/g, ' ')}</span>}
          </button>
        )}
      </div>
      {p.planSummary && planOpen && <div className="plan-summary pre">{p.planSummary}</div>}
      {adding && <NewTaskForm pid={p.id} onDone={() => setAdding(false)} />}
      <div className="board">
        {COLUMNS.map(([c, label]) => (
          <div key={c} className={`column col-${c}`}>
            <div className="col-head">{label} <span className="muted">{byCol(c).length}</span></div>
            {byCol(c).map((t) => <TaskCard key={t.id} t={t} onOpen={setOpen} active={activeTasks.has(t.id)} tokens={taskTokens[t.id]} />)}
          </div>
        ))}
      </div>
      {task && <TaskModal project={p} task={task} runs={state.runs} liveLogs={liveLogs} onClose={() => setOpen(null)} />}
    </div>
  )
}
