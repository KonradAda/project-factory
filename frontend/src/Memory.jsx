import React, { useEffect, useState } from 'react'
import { api } from './api.js'
import Markdown from './Markdown.jsx'

const FILES = [
  ['memory', 'Pamięć (CLAUDE.md)'],
  ['spec', 'Specyfikacja'],
  ['progress', 'Postęp'],
  ['readme', 'README'],
  ['setup', 'Instalacja (SETUP)'],
  ['architecture', 'Architektura'],
  ['decisions', 'Decyzje'],
  ['notes', 'Notatki orkiestratora'],
  ['history', 'Archiwum notatek'],
]

export default function Memory({ projectId }) {
  const [name, setName] = useState('memory')
  const [file, setFile] = useState(null)
  const [draft, setDraft] = useState(null)
  const [git, setGit] = useState(null)
  const [msg, setMsg] = useState('')
  const [raw, setRaw] = useState(false)

  const load = () => {
    setDraft(null)
    if (name === 'git') api.git(projectId).then(setGit)
    else api.file(projectId, name).then(setFile)
  }
  useEffect(load, [projectId, name])

  const save = async () => {
    try {
      await api.saveFile(projectId, name, draft)
      setMsg('Zapisano.')
      load()
    } catch (e) { setMsg(e.message) }
  }

  return (
    <div className="panel">
      <div className="row">
        {[...FILES, ['git', 'Historia git']].map(([k, l]) => (
          <button key={k} className={name === k ? 'tab active' : 'tab'} onClick={() => { setName(k); setMsg('') }}>{l}</button>
        ))}
        <div className="spacer" />
        <button onClick={load}>↻ Odśwież</button>
      </div>
      {name === 'git' ? (
        <>
          <div className="muted">Repozytorium lokalne: {git?.path}</div>
          <pre className="doc">{git?.log || '(brak commitów)'}</pre>
        </>
      ) : file && (
        <>
          <div className="row">
            <span className="muted">{file.path}</span>
            <div className="spacer" />
            {draft === null && <label className="row" style={{ margin: 0 }}><input type="checkbox" checked={raw} onChange={(e) => setRaw(e.target.checked)} /> surowy tekst</label>}
            {draft === null
              ? <button onClick={() => setDraft(file.content)}>✎ Edytuj</button>
              : <><button className="primary" onClick={save}>Zapisz</button><button onClick={() => setDraft(null)}>Anuluj</button></>}
            {msg && <span className="muted">{msg}</span>}
          </div>
          {draft === null
            ? (file.content
              ? (raw ? <pre className="doc">{file.content}</pre> : <Markdown className="doc-md" text={file.content} />)
              : <pre className="doc">(pusty – zostanie uzupełniony przez agentów)</pre>)
            : <textarea className="doc-edit" value={draft} onChange={(e) => setDraft(e.target.value)} />}
        </>
      )}
    </div>
  )
}
