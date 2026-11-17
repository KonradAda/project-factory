import React, { useEffect, useState } from 'react'
import { api } from './api.js'

// ustawienia "▶ Uruchom" / "🌐 Otwórz": skrypt startowy aplikacji i jej adres
export default function LaunchSettings({ project, onClose, onSaved }) {
  const [script, setScript] = useState(project.runScript || '')
  const [url, setUrl] = useState(project.appUrl || '')
  const [candidates, setCandidates] = useState([])
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => { api.launchInfo(project.id).then((d) => setCandidates(d.candidates || [])).catch(() => {}) }, [project.id])
  const save = async (e) => {
    e.preventDefault()
    setBusy(true); setErr('')
    try { await api.saveLaunch(project.id, script, url); onSaved() } catch (e) { setErr(e.message) } finally { setBusy(false) }
  }
  return (
    <form className="pub-panel" onSubmit={save}>
      <b>▶ Uruchamianie aplikacji</b>
      <label className="pub-field">
        <span className="muted">Skrypt uruchamiający (.cmd, .bat, .ps1) – ścieżka względem folderu projektu albo pełna</span>
        <input value={script} onChange={(e) => setScript(e.target.value)} placeholder="np. scripts\run.cmd albo C:\…\start.cmd" list="launch-candidates" autoFocus />
        <datalist id="launch-candidates">{candidates.map((c) => <option key={c} value={c} />)}</datalist>
      </label>
      {candidates.length > 0 && (
        <div className="row">
          <span className="muted">Znalezione:</span>
          {candidates.map((c) => <button type="button" key={c} className="link" onClick={() => setScript(c)}>{c}</button>)}
        </div>
      )}
      <label className="pub-field">
        <span className="muted">Adres aplikacji (otwierany przyciskiem 🌐 w nowej karcie)</span>
        <input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="np. http://localhost:5173" />
      </label>
      <div className="row">
        <button className="primary" disabled={busy}>{busy ? 'Zapisuję…' : 'Zapisz'}</button>
        <button type="button" onClick={onClose}>Anuluj</button>
      </div>
      {err && <div className="note err">{err}</div>}
    </form>
  )
}
