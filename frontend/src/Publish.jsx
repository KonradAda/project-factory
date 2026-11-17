import React, { useEffect, useState } from 'react'
import { api } from './api.js'

// Publikacja projektu na GitHub: Fabryka ustawia remote "origin" i wypycha gałąź główną (+ opcjonalny tag wersji).
export default function Publish({ project, openTasks, onClose }) {
  const [st, setSt] = useState(null)
  const [url, setUrl] = useState('')
  const [create, setCreate] = useState(false)
  const [repo, setRepo] = useState(project.workspace)
  const [pub, setPub] = useState(false)
  const [tag, setTag] = useState('')
  const [msg, setMsg] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [log, setLog] = useState('')

  const load = () => api.publishStatus(project.id).then((s) => {
    setSt(s)
    setUrl(s.remote || '')
    setTag((t) => t || (s.tags?.length ? '' : 'v0.1.0-mvp'))
  }).catch((e) => setErr(e.message))
  useEffect(() => { load() }, [project.id])

  const send = async () => {
    setBusy(true); setErr(''); setLog('')
    try {
      const body = { tag, message: msg }
      if (create && !st.remote) Object.assign(body, { create: repo, public: pub })
      else body.remoteUrl = url
      const r = await api.publish(project.id, body)
      setLog(r.log || 'Wysłano.')
      setSt(r.status); setTag(''); setMsg('')
    } catch (e) { setErr(e.message) } finally { setBusy(false) }
  }

  if (!st) return <div className="pub-panel">{err ? <div className="note err">{err}</div> : 'Ładowanie…'}</div>
  const canCreate = st.gh && !st.remote
  return (
    <div className="pub-panel">
      <div className="row">
        <b>🚀 Wyślij na GitHub</b>
        <span className="muted">gałąź <code>{st.branch}</code> · {st.head}</span>
        <div className="spacer" />
        <button type="button" className="stat-btn" onClick={onClose}>✕</button>
      </div>

      {st.remote && (
        <div className="muted">
          Zdalne repo: <code>{st.remote}</code> — {st.ahead === 0 ? 'aktualne' : st.ahead > 0 ? `${st.ahead} commit(ów) do wysłania` : 'gałąź jeszcze nie wysłana'}
          {st.tags?.length > 0 && <> · tagi: {st.tags.slice(0, 5).join(', ')}</>}
        </div>
      )}
      {openTasks > 0 && <div className="note">Zostało {openTasks} niedokończonych zadań – wyślę tylko to, co już jest zacommitowane.</div>}
      {st.suspicious?.length > 0 && (
        <div className="note err">W gicie są pliki wyglądające na sekrety: {st.suspicious.join(', ')}. Usuń je z repozytorium (git rm --cached) i dodaj do .gitignore – do tego czasu wysyłka jest zablokowana.</div>
      )}

      {canCreate && (
        <label className="row" style={{ margin: 0 }}>
          <input type="checkbox" style={{ width: 'auto' }} checked={create} onChange={(e) => setCreate(e.target.checked)} />
          utwórz nowe repo przez <code>gh</code>
        </label>
      )}
      {create && canCreate ? (
        <div className="row">
          <input value={repo} onChange={(e) => setRepo(e.target.value)} placeholder="nazwa lub user/nazwa" />
          <label className="row" style={{ margin: 0 }}>
            <input type="checkbox" style={{ width: 'auto' }} checked={pub} onChange={(e) => setPub(e.target.checked)} /> publiczne
          </label>
        </div>
      ) : (
        <label className="pub-field">
          <span className="muted">Adres repozytorium{!st.remote && ' – utwórz na GitHubie puste repo (bez README/licencji) i wklej jego adres'}</span>
          <input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://github.com/<user>/<repo>.git" />
        </label>
      )}

      <div className="row">
        <label className="pub-field">
          <span className="muted">Tag wersji (opcjonalnie)</span>
          <input value={tag} onChange={(e) => setTag(e.target.value)} placeholder="np. v0.1.0-mvp" />
        </label>
        <label className="pub-field grow">
          <span className="muted">Opis wersji</span>
          <input value={msg} onChange={(e) => setMsg(e.target.value)} placeholder={`${project.name} ${tag || ''}`.trim()} />
        </label>
      </div>

      <div className="row">
        <button className="primary" disabled={busy || st.suspicious?.length > 0 || (!url.trim() && !(create && canCreate))} onClick={send}>
          {busy ? 'Wysyłam…' : '⬆ Wyślij'}
        </button>
        <span className="muted">Przy pierwszym wysłaniu Git może otworzyć okno logowania do GitHuba.</span>
      </div>
      {err && <div className="note err">{err}</div>}
      {log && <pre className="doc pub-log">{log}</pre>}
    </div>
  )
}
