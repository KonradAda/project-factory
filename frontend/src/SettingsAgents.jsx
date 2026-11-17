import React, { useState } from 'react'
import { ROLES } from './api.js'
import { Field } from './SettingsUI.jsx'

const MODELS = ['opus', 'sonnet', 'haiku', 'fable']
const EFFORTS = ['low', 'medium', 'high', 'xhigh', 'max']

const ROLE_INFO = {
  orchestrator: { icon: '🧭', desc: 'Rozmawia z Tobą, pisze specyfikację, planuje zadania i decyduje przy problemach. Jedna długa sesja na projekt.' },
  analyst: { icon: '🔎', desc: 'Analiza domeny, model danych, kontrakty API – wynik zapisuje w docs/.' },
  developer: { icon: '🛠', desc: 'Implementuje zadania, buduje projekt i uruchamia testy.' },
  reviewer: { icon: '🧐', desc: 'Krytyczne code review zmian. Tylko odczyt – nie może zmieniać kodu.' },
  tester: { icon: '🧪', desc: 'Pisze i uruchamia testy dla kryteriów akceptacji.' },
}

const TOOLS = [
  ['Read', 'czytanie plików'],
  ['Glob', 'szukanie plików'],
  ['Grep', 'szukanie w treści'],
  ['Write', 'tworzenie plików'],
  ['Edit', 'edycja plików'],
  ['Bash', 'komendy (bash)'],
  ['PowerShell', 'komendy (PowerShell)'],
  ['WebSearch', 'wyszukiwanie w sieci'],
  ['Task', 'sub-agenci'],
  ['TaskStop', 'zatrzymywanie sub-agentów / procesów w tle'],
]

function ToolChips({ value, onChange }) {
  const list = (value || '').split(',').map((s) => s.trim()).filter(Boolean)
  const has = (t) => list.includes(t)
  const toggle = (t) => onChange((has(t) ? list.filter((x) => x !== t) : [...list, t]).join(','))
  const extra = list.filter((t) => !TOOLS.some(([k]) => k === t))
  return (
    <div className="chips">
      {TOOLS.map(([t, d]) => (
        <button type="button" key={t} title={d} className={has(t) ? 'chip on' : 'chip'} onClick={() => toggle(t)}>{t}</button>
      ))}
      {extra.map((t) => <button type="button" key={t} className="chip on" title="narzędzie spoza listy – kliknij, aby usunąć" onClick={() => toggle(t)}>{t} ✕</button>)}
    </div>
  )
}

export function RoleCard({ role, cfg, prompt, onCfg, onPrompt, onReset }) {
  const [open, setOpen] = useState(false)
  const info = ROLE_INFO[role] || { icon: '🤖', desc: '' }
  return (
    <div className="role-card">
      <div className="role-head">
        <span className="role-icon">{info.icon}</span>
        <div>
          <b>{ROLES[role] || role}</b>
          <div className="muted small">{info.desc}</div>
        </div>
      </div>
      <div className="role-grid">
        <Field label="Model">
          <select value={cfg?.model || ''} onChange={(e) => onCfg({ model: e.target.value })}>
            {cfg?.model && !MODELS.includes(cfg.model) && <option>{cfg.model}</option>}
            {MODELS.map((m) => <option key={m}>{m}</option>)}
          </select>
        </Field>
        <Field label="Effort">
          <select value={cfg?.effort || ''} onChange={(e) => onCfg({ effort: e.target.value })}>
            <option value="">domyślny</option>
            {EFFORTS.map((x) => <option key={x}>{x}</option>)}
          </select>
        </Field>
      </div>
      <Field label="Narzędzia">
        <ToolChips value={cfg?.tools} onChange={(tools) => onCfg({ tools })} />
      </Field>
      <div className="row">
        <button onClick={() => setOpen(!open)}>{open ? '▾ Ukryj prompt' : '▸ Prompt systemowy'}</button>
        {open && <button onClick={onReset}>Przywróć domyślny</button>}
      </div>
      {open && (
        <>
          {role === 'orchestrator' && <p className="muted small">Orkiestrator zapamiętuje prompt na starcie sesji – zmiana zadziała po „🧹 Odśwież kontekst” albo w nowych projektach.</p>}
          <textarea className="doc-edit" value={prompt || ''} onChange={(e) => onPrompt(e.target.value)} />
        </>
      )}
    </div>
  )
}

// skrót do nagłówka sekcji: "Orkiestrator opus · Developer sonnet · …"
export function rolesSummary(roles, cfgRoles) {
  return roles.map((r) => `${ROLES[r] || r} ${cfgRoles?.[r]?.model || '–'}`).join(' · ')
}
