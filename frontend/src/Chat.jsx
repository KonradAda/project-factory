import React, { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { api, ROLES, fmtTime } from './api.js'
import Markdown from './Markdown.jsx'

const MAX_IMAGE = 10 * 1024 * 1024
const MAX_IMAGES = 8

function JobsBar({ project, jobs }) {
  const [open, setOpen] = useState(null)
  const [log, setLog] = useState('')
  const running = (jobs || []).filter((j) => j.status === 'running')
  useEffect(() => {
    if (!open) return
    let stop = false
    const load = () => api.jobLog(project.id, open).then((r) => { if (!stop) setLog(r.log) }).catch(() => {})
    load()
    const t = setInterval(load, 3000)
    return () => { stop = true; clearInterval(t) }
  }, [open, project.id])
  if (!running.length) return null
  const cancel = async (j) => {
    if (!confirm(`Przerwać zadanie w tle „${j.title}”?`)) return
    try { await api.cancelJob(project.id, j.id) } catch (e) { alert(e.message) }
  }
  return (
    <div className="jobs-bar">
      {running.map((j) => (
        <div key={j.id} className="job">
          <div className="job-head">
            <span className="spinner" />
            <b>{j.title}</b>
            <span className="muted small">w tle od {fmtTime(j.startedAt)} – orkiestrator odezwie się sam po zakończeniu</span>
            <div className="spacer" />
            <button type="button" onClick={() => setOpen(open === j.id ? null : j.id)}>{open === j.id ? 'Ukryj log' : 'Log'}</button>
            <button type="button" className="danger" onClick={() => cancel(j)}>Przerwij</button>
          </div>
          {open === j.id && <pre className="job-log">{log || '…'}</pre>}
        </div>
      ))}
    </div>
  )
}

export default function Chat({ state }) {
  const p = state.project
  const [text, setText] = useState('')
  const [err, setErr] = useState('')
  const [images, setImages] = useState([]) // [{ name, data (data URL) }]
  const [drag, setDrag] = useState(false)
  const fileRef = useRef(null)
  const listRef = useRef(null)
  const nearBottom = useRef(true)
  const orchBusy = p.busy && p.busy.startsWith('Orkiestrator')

  // po wejściu do czatu – od razu na dole (przed narysowaniem, bez animacji)
  useLayoutEffect(() => {
    const el = listRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [])
  // nowa wiadomość – płynnie w dół, ale tylko gdy i tak jesteś przy końcu (nie wyrywa, gdy czytasz starsze)
  const firstRender = useRef(true)
  useEffect(() => {
    if (firstRender.current) { firstRender.current = false; return }
    const el = listRef.current
    if (el && nearBottom.current) el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' })
  }, [state.messages.length, orchBusy])
  const onScroll = () => {
    const el = listRef.current
    if (el) nearBottom.current = el.scrollHeight - el.scrollTop - el.clientHeight < 150
  }

  const addFiles = (files) => {
    const imgs = [...files].filter((f) => f.type.startsWith('image/'))
    if (!imgs.length) return false
    for (const f of imgs) {
      if (f.size > MAX_IMAGE) { setErr(`„${f.name || 'obraz'}” jest za duży (max 10 MB)`); continue }
      const r = new FileReader()
      r.onload = () => setImages((cur) => (cur.length >= MAX_IMAGES ? cur : [...cur, { name: f.name || 'zrzut.png', data: r.result }]))
      r.readAsDataURL(f)
    }
    return true
  }
  const onPaste = (e) => { if (addFiles(e.clipboardData?.files || [])) e.preventDefault() }
  const onDrop = (e) => { e.preventDefault(); setDrag(false); addFiles(e.dataTransfer?.files || []) }

  const send = async (e, grill = false) => {
    e?.preventDefault()
    if (!text.trim() && !grill && !images.length) return
    setErr('')
    try {
      await api.chat(p.id, text, grill, images)
      setText('')
      setImages([])
    } catch (e) { setErr(e.message) }
  }

  return (
    <div className="panel chat">
      <div className="messages" ref={listRef} onScroll={onScroll}>
        {state.messages.map((m) => (
          <div key={m.id} className={`msg msg-${m.author}`}>
            <div className="msg-head">
              <b>{ROLES[m.author] || m.author}</b>
              {m.taskId ? <span className="tag">#{m.taskId}</span> : null}
              <span className="muted">{fmtTime(m.time)}</span>
            </div>
            <Markdown className="msg-md" text={m.text} />
            {m.images?.length > 0 && (
              <div className="msg-images">
                {m.images.map((n) => (
                  <a key={n} href={api.uploadUrl(p.id, n)} target="_blank" rel="noreferrer"><img src={api.uploadUrl(p.id, n)} alt="załącznik" /></a>
                ))}
              </div>
            )}
          </div>
        ))}
        {orchBusy && <div className="msg msg-orchestrator"><span className="spinner" /> {p.busy}</div>}
      </div>
      <JobsBar project={p} jobs={state.jobs} />
      {err && <div className="error">{err}</div>}
      {images.length > 0 && (
        <div className="attach-row">
          {images.map((im, i) => (
            <div key={i} className="attach">
              <img src={im.data} alt={im.name} title={im.name} />
              <button type="button" title="Usuń" onClick={() => setImages(images.filter((_, j) => j !== i))}>✕</button>
            </div>
          ))}
        </div>
      )}
      <form className={drag ? 'composer dragging' : 'composer'} onSubmit={send}
        onDragOver={(e) => { e.preventDefault(); setDrag(true) }} onDragLeave={() => setDrag(false)} onDrop={onDrop}>
        <textarea rows={3} value={text} onChange={(e) => setText(e.target.value)} onPaste={onPaste}
          onKeyDown={(e) => { if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) send(e) }}
          placeholder={p.phase === 'interview' ? 'Odpowiedz orkiestratorowi… (Ctrl+Enter wysyła, Ctrl+V wkleja zrzut ekranu)' : 'Napisz do orkiestratora – zmiany, pytania, „jedziemy dalej”… (Ctrl+Enter)'} />
        <div className="form">
          <button className="primary" disabled={!text.trim() && !images.length}>Wyślij</button>
          <div className="composer-tools">
            <button type="button" className="icon-btn" title="Załącz obraz (możesz też wkleić Ctrl+V albo przeciągnąć plik)" onClick={() => fileRef.current?.click()}>📎</button>
            <input ref={fileRef} type="file" accept="image/png,image/jpeg,image/gif,image/webp" multiple hidden
              onChange={(e) => { addFiles(e.target.files || []); e.target.value = '' }} />
            <button type="button" disabled={orchBusy} onClick={(e) => send(e, true)}
              title="Tryb maglowania (grill-me): orkiestrator przepytuje Cię rundami pytań z rekomendacjami, aż wszystko będzie jasne. Tekst w polu (opcjonalny) zawęzi temat.">
              🔥 Przemagluj mnie
            </button>
          </div>
        </div>
      </form>
    </div>
  )
}
