import React, { useState } from 'react'

// Wspólne klocki strony Ustawień.

export function Field({ label, hint, children }) {
  return (
    <div className="field">
      <div className="field-label">{label}{hint && <small className="muted">{hint}</small>}</div>
      <div className="field-input">{children}</div>
    </div>
  )
}

const OPEN_KEY = 'fabryka.settingsOpen'
function loadOpen() {
  try { return JSON.parse(localStorage.getItem(OPEN_KEY)) || {} } catch { return {} }
}

// Section – zwijana sekcja: nagłówek z ikoną, tytułem i jednym zdaniem o bieżącym stanie (summary).
// Stan rozwinięcia zapamiętany w przeglądarce.
export function Section({ id, icon, title, summary, children }) {
  const [open, setOpen] = useState(() => !!loadOpen()[id])
  const toggle = () => {
    const next = !open
    setOpen(next)
    try { localStorage.setItem(OPEN_KEY, JSON.stringify({ ...loadOpen(), [id]: next })) } catch { /* brak storage */ }
  }
  return (
    <section className={open ? 'panel settings-section open' : 'panel settings-section'}>
      <button type="button" className="section-head" aria-expanded={open} onClick={toggle}>
        <span className="section-chevron">{open ? '▾' : '▸'}</span>
        <span className="section-icon">{icon}</span>
        <span className="section-title">{title}</span>
        {summary && <span className="section-summary muted small">{summary}</span>}
      </button>
      {open && <div className="section-body">{children}</div>}
    </section>
  )
}

// Info – dłuższe wyjaśnienie schowane pod "ℹ Więcej".
export function Info({ children }) {
  const [open, setOpen] = useState(false)
  return (
    <div className="info">
      <button type="button" className="link small" onClick={() => setOpen(!open)}>{open ? 'ℹ Mniej' : 'ℹ Więcej'}</button>
      {open && <div className="muted small info-body">{children}</div>}
    </div>
  )
}
