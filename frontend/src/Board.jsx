import React, { useEffect, useState } from 'react'
import { api, ROLES, fmtTime } from './api.js'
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

function TaskCard({ t, onOpen, active }) {
  return (
    <div className={`card ${active ? 'card-active' : ''} ${!active && t.paused && !t.held && t.status !== 'done' ? 'card-paused' : ''} ${t.held ? 'card-held' : ''}`} onClick={() => onOpen(t.id)}>
      <div className="card-head">
        <span className="tag">#{t.id}</span>
        <span className={`role role-${t.role}`}>{ROLES[t.role]}</span>
        {t.attempts > 0 && <span className="tag warn" title="nieudane próby">↺{t.attempts}</span>}
        {t.conflicts?.length > 0 && <span className="tag warn" title={'Konflikt scalania: ' + t.conflicts.join(', ')}>⚠ konflikt</span>}
        {t.mode === 'worktree' && <span className="tag" title={t.worktree ? 'Osobny git worktree: ' + t.branch : 'Osobny git worktree (po scaleniu usunięty)'}>⑂</span>}
        {active && <span className="spinner" />}
        {t.held && <span className="tag held card-corner" title="Pominięte na razie – agenci go nie biorą, dopóki go nie przywrócisz">⏭ odłożone</span>}
        {!active && !t.held && t.paused && t.status !== 'done' && <span className="tag paused card-corner" title="Etap przerwany pauzą/restartem – po wznowieniu agent go dokończy">zatrzymane</span>}
      </div>
      <div className={t.status === 'cancelled' ? 'strike muted' : ''}>{t.title}</div>
      <small className="muted">{t.pipeline.flatMap((r, i) => [i > 0 ? ' → ' : null, i === t.stage ? <b key={i}>{r}</b> : <span key={i}>{r}</span>])}</small>
    </div>
  )
}

function TaskModal({ project, task, runs, liveLogs, onClose }) {
  const [edit, setEdit] = useState(null)
  const [answer, setAnswer] = useState('')
  const [comment, setComment] = useState('')
  const [openRun, setOpenRun] = useState(null)
  const [err, setErr] = useState('')
  const pid = project.id
  const wrap = (fn) => async (...a) => { setErr(''); try { await fn(...a) } catch (e) { setErr(e.message) } }

  const save = wrap(async () => {
    await api.updateTask(pid, { ...task, ...edit, acceptance: edit.acceptanceText.split('\n').map((s) => s.trim()).filter(Boolean) })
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

  return (
    <div className="modal-bg" onClick={onClose}>
      <div className="modal" onClick={(e) => e.stopPropagation()}>
        <div className="title-row">
          <h3>#{task.id} {task.title}</h3>
          <div className="spacer" />
          <button onClick={onClose}>✕</button>
        </div>
        <div className="muted">
          {ROLES[task.role]} · status: <b>{task.status}</b> · etap: {task.pipeline.join(' → ')} ({task.stage + 1 > task.pipeline.length ? 'koniec' : task.pipeline[task.stage]})
          {task.dependsOn?.length ? ` · zależy od: ${task.dependsOn.map((d) => '#' + d).join(', ')}` : ''}
        </div>
        {err && <div className="error">{err}</div>}

        {task.status === 'blocked' && (
          <div className="notice">
            <b>❓ Pytanie:</b> <Markdown text={task.question} />
            <textarea rows={3} value={answer} onChange={(e) => setAnswer(e.target.value)} placeholder="Twoja odpowiedź / decyzja…" />
            <button className="primary" disabled={!answer.trim()} onClick={wrap(async () => { await api.answer(pid, task.id, answer); setAnswer('') })}>Odpowiedz i odblokuj</button>
          </div>
        )}

        {edit ? (
          <div className="form">
            <label>Tytuł</label>
            <input value={edit.title} onChange={(e) => setEdit({ ...edit, title: e.target.value })} />
            <label>Rola</label>
            <select value={edit.role} onChange={(e) => setEdit({ ...edit, role: e.target.value })}>
              <option value="developer">Developer (→ review → testy)</option>
              <option value="analyst">Analityk</option>
              <option value="tester">Tester</option>
            </select>
            <label>Opis</label>
            <textarea rows={8} value={edit.description} onChange={(e) => setEdit({ ...edit, description: e.target.value })} />
            <label>Kryteria akceptacji (jedno na linię)</label>
            <textarea rows={5} value={edit.acceptanceText} onChange={(e) => setEdit({ ...edit, acceptanceText: e.target.value })} />
            <label>Zależy od (numery zadań, po przecinku)</label>
            <input value={edit.depsText} onChange={(e) => setEdit({ ...edit, depsText: e.target.value, dependsOn: e.target.value.split(',').map((s) => parseInt(s.replace('#', ''))).filter((n) => !isNaN(n)) })} />
            <div className="row">
              <button className="primary" onClick={save}>Zapisz</button>
              <button onClick={() => setEdit(null)}>Anuluj</button>
            </div>
          </div>
        ) : (
          <>
            <h4>Opis</h4>
            <Markdown text={task.description} />
            {task.acceptance?.length > 0 && (<><h4>Kryteria akceptacji</h4><ul>{task.acceptance.map((a, i) => <li key={i}>{a}</li>)}</ul></>)}
            <div className="row">
              <button onClick={() => setEdit({ ...task, acceptanceText: (task.acceptance || []).join('\n'), depsText: (task.dependsOn || []).join(', ') })}>✎ Edytuj</button>
              {task.status !== 'done' && task.status !== 'cancelled' && (task.held
                ? <button className="primary" title="Agenci znowu będą realizować to zadanie (od miejsca, w którym skończyli)" onClick={wrap(() => api.holdTask(pid, task.id, false))}>↩ Przywróć</button>
                : <button title="Odłóż zadanie: jeśli agent nad nim pracuje, zostanie zatrzymany; postęp zostaje, możesz je później przywrócić" onClick={wrap(() => api.holdTask(pid, task.id, true))}>⏭ Pomiń na razie</button>)}
              <button onClick={() => setStatus('todo')}>↺ Od nowa</button>
              <button onClick={() => setStatus('done')}>✔ Oznacz jako gotowe</button>
              <button onClick={() => setStatus('cancelled')}>⦸ Anuluj zadanie</button>
              <button className="danger" onClick={wrap(async () => { if (confirm('Usunąć zadanie?')) { await api.deleteTask(pid, task.id); onClose() } })}>🗑 Usuń</button>
            </div>
          </>
        )}

        <h4>Historia</h4>
        {(task.comments || []).map((c, i) => (
          <div key={i} className={`comment msg-${c.author}`}>
            <div className="msg-head"><b>{ROLES[c.author] || c.author}</b> <span className="muted">{fmtTime(c.time)}</span></div>
            <Markdown text={c.text} />
          </div>
        ))}
        <div className="row">
          <input style={{ flex: 1 }} value={comment} onChange={(e) => setComment(e.target.value)} placeholder="Dodaj uwagę dla agentów (zobaczą ją w kolejnym etapie)…" />
          <button disabled={!comment.trim()} onClick={wrap(async () => { await api.comment(pid, task.id, comment); setComment('') })}>Dodaj</button>
        </div>

        <h4>Uruchomienia agentów</h4>
        {taskRuns.length === 0 && <div className="muted">Brak.</div>}
        {taskRuns.map((r) => (
          <div key={r.id} className="run">
            <div className="run-head" onClick={() => setOpenRun(openRun === r.id ? null : r.id)}>
              <span className={`status status-${r.status}`}>{r.status}</span> <b>{ROLES[r.role]}</b> ({r.model}) · {fmtTime(r.startedAt)} · ${r.costUsd.toFixed(3)} <span className="muted">{r.summary?.slice(0, 120)}</span>
            </div>
            {openRun === r.id && <LogView projectId={pid} runId={r.id} live={liveLogs[r.id]} />}
          </div>
        ))}
      </div>
    </div>
  )
}

function NewTaskForm({ pid, onDone }) {
  const [t, setT] = useState({ title: '', description: '', role: 'developer', acc: '' })
  const [err, setErr] = useState('')
  const submit = async () => {
    try {
      await api.addTask(pid, { title: t.title, description: t.description, role: t.role, acceptance: t.acc.split('\n').map((s) => s.trim()).filter(Boolean) })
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
      {err && <div className="error">{err}</div>}
      <div className="row"><button className="primary" disabled={!t.title.trim()} onClick={submit}>Dodaj</button><button onClick={onDone}>Anuluj</button></div>
    </div>
  )
}

export default function Board({ state, liveLogs }) {
  const [open, setOpen] = useState(null)
  const [adding, setAdding] = useState(false)
  const p = state.project
  const activeTasks = new Set((p.workers || []).map((w) => w.taskId))
  const task = state.tasks.find((t) => t.id === open)
  const byCol = (c) => state.tasks.filter((t) => (c === 'done' ? t.status === 'done' || t.status === 'cancelled' : t.status === c))

  return (
    <div>
      {p.planSummary && <div className="panel"><b>Plan:</b> <span className="pre">{p.planSummary}</span></div>}
      <div className="row"><button onClick={() => setAdding(!adding)}>+ Dodaj zadanie</button></div>
      {adding && <NewTaskForm pid={p.id} onDone={() => setAdding(false)} />}
      <div className="board">
        {COLUMNS.map(([c, label]) => (
          <div key={c} className={`column col-${c}`}>
            <div className="col-head">{label} <span className="muted">{byCol(c).length}</span></div>
            {byCol(c).map((t) => <TaskCard key={t.id} t={t} onOpen={setOpen} active={activeTasks.has(t.id)} />)}
          </div>
        ))}
      </div>
      {task && <TaskModal project={p} task={task} runs={state.runs} liveLogs={liveLogs} onClose={() => setOpen(null)} />}
    </div>
  )
}
