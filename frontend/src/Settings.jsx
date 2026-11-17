import React, { useEffect, useState } from 'react'
import { api, ROLES } from './api.js'
import { SOUNDS, playSound, showNotification, notifyPermission, requestNotify } from './alerts.js'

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

function Field({ label, hint, children }) {
  return (
    <div className="field">
      <div className="field-label">{label}{hint && <small className="muted">{hint}</small>}</div>
      <div className="field-input">{children}</div>
    </div>
  )
}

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

function AlertsSection({ alerts, onChange }) {
  const [perm, setPerm] = useState(notifyPermission())
  const set = (i, patch) => onChange(alerts.map((a, j) => (j === i ? { ...a, ...patch } : a)))
  const add = () => {
    const last = alerts.length ? alerts[alerts.length - 1].percent : 40
    onChange([...alerts, { percent: Math.min(100, last + 10), sound: 'chime' }])
  }
  const enable = async () => setPerm(await requestNotify())
  const test = (a) => {
    playSound(a.sound)
    showNotification('Fabryka Projektów – test', `Tak będzie wyglądać powiadomienie o progu ${a.percent}% limitu 5 h.`)
  }
  return (
    <section className="panel">
      <h3>🔔 Powiadomienia o limicie 5 h</h3>
      <p className="muted small">
        Po przekroczeniu progu: dźwięk + okienko Windows + komunikat w Fabryce. Każdy próg odzywa się raz na okno 5 h.
        Działa, gdy karta Fabryki jest otwarta w przeglądarce (może być w tle / zminimalizowana).
      </p>
      <div className="alerts">
        {alerts.length === 0 && <div className="muted">Brak progów – powiadomienia wyłączone.</div>}
        {alerts.map((a, i) => (
          <div key={i} className="alert-row">
            <span className="muted">przy</span>
            <input type="number" min={1} max={100} step={5} value={a.percent}
              onChange={(e) => set(i, { percent: parseFloat(e.target.value) || 0 })} />
            <span className="muted">%</span>
            <select value={a.sound} onChange={(e) => set(i, { sound: e.target.value })}>
              {Object.entries(SOUNDS).map(([k, l]) => <option key={k} value={k}>{l}</option>)}
            </select>
            <button type="button" title="Odtwórz dźwięk i pokaż przykładowe powiadomienie" onClick={() => test(a)}>▶ Test</button>
            <button type="button" className="danger" title="Usuń próg" onClick={() => onChange(alerts.filter((_, j) => j !== i))}>✕</button>
          </div>
        ))}
      </div>
      <div className="row">
        <button type="button" onClick={add}>+ Dodaj próg</button>
        <div className="spacer" />
        {perm === 'granted' && <span className="muted small">✅ Okienka Windows włączone</span>}
        {perm === 'default' && <button type="button" className="primary" onClick={enable}>Włącz okienka Windows</button>}
        {perm === 'denied' && <span className="muted small">⚠ Okienka zablokowane w przeglądarce – odblokuj je przy adresie strony (ikona kłódki → Powiadomienia). Dźwięk i komunikat w Fabryce działają dalej.</span>}
        {perm === 'unsupported' && <span className="muted small">Przeglądarka nie obsługuje okienek systemowych.</span>}
      </div>
    </section>
  )
}

function StandardsSection({ text, onChange, onReset }) {
  const [open, setOpen] = useState(false)
  return (
    <section className="panel">
      <h3>📐 Standard projektu</h3>
      <p className="muted small">
        Wspólne zasady dla każdego budowanego projektu: krótki CLAUDE.md z indeksem do docs/, docs/SETUP.md, wzory konfiguracji (*.example),
        scripts/setup.ps1, brak ścieżek bezwzględnych – tak, żeby projekt dało się przenieść na inny komputer albo wypchnąć na GitHuba.
        Dołączany do promptu każdej roli. Pusty = wyłączony.
      </p>
      <div className="row">
        <button onClick={() => setOpen(!open)}>{open ? '▾ Ukryj' : '▸ Pokaż / edytuj'}</button>
        {open && <button onClick={onReset}>Przywróć domyślny</button>}
      </div>
      {open && <textarea className="doc-edit" value={text || ''} onChange={(e) => onChange(e.target.value)} />}
    </section>
  )
}

function RoleCard({ role, cfg, prompt, onCfg, onPrompt, onReset }) {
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
        <Field label="Effort" hint="więcej = dokładniej, ale drożej">
          <select value={cfg?.effort || ''} onChange={(e) => onCfg({ effort: e.target.value })}>
            <option value="">domyślny</option>
            {EFFORTS.map((x) => <option key={x}>{x}</option>)}
          </select>
        </Field>
      </div>
      <Field label="Narzędzia" hint="mniej narzędzi = mniej tokenów">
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

export default function Settings() {
  const [data, setData] = useState(null)
  const [msg, setMsg] = useState('')
  const [dirty, setDirty] = useState(false)
  useEffect(() => { api.config().then(setData) }, [])
  if (!data) return <div className="panel">Ładowanie…</div>
  const cfg = data.config
  const update = (d) => { setData(d); setDirty(true); setMsg('') }
  const setCfg = (patch) => update({ ...data, config: { ...cfg, ...patch } })
  const setRoleCfg = (r, patch) => setCfg({ roles: { ...cfg.roles, [r]: { ...cfg.roles[r], ...patch } } })
  const setPrompt = (r, text) => update({ ...data, prompts: { ...data.prompts, [r]: text } })

  const save = async () => {
    try { await api.saveConfig(cfg, data.prompts); setMsg('Zapisano.'); setDirty(false) } catch (e) { setMsg(e.message) }
  }
  const reset = async (role) => {
    if (!confirm(role === 'standards' ? 'Przywrócić domyślny „Standard projektu”?' : `Przywrócić domyślny prompt roli „${ROLES[role]}”?`)) return
    const r = await api.resetPrompt(role)
    setData({ ...data, prompts: { ...data.prompts, [role]: r.prompt } })
  }

  return (
    <div className="settings">
      <h2>Ustawienia agentów</h2>

      <section className="panel">
        <h3>⚙ Ogólne</h3>
        <Field label="Ścieżka do Claude CLI">
          <input value={cfg.claudePath} onChange={(e) => setCfg({ claudePath: e.target.value })} />
        </Field>
        <Field label="Limit kontekstu orkiestratora (tokeny)" hint="po przekroczeniu zapisuje notatki do docs/ORCHESTRATOR_NOTES.md i zaczyna nową sesję">
          <input type="number" min={20000} step={10000} value={cfg.orchContextLimit} onChange={(e) => setCfg({ orchContextLimit: parseInt(e.target.value) || 120000 })} />
        </Field>
        <Field label="Zatrzymaj przy zużyciu limitu 5 h (%)" hint="wznowienie automatycznie po odnowieniu; 100 = wyłączone">
          <input type="number" min={10} max={100} step={5} value={cfg.usageStopPercent} onChange={(e) => setCfg({ usageStopPercent: parseFloat(e.target.value) || 90 })} />
        </Field>
        <label className="check" title="Cache promptu żyje 1 h od ostatniego wywołania orkiestratora. Po wygaśnięciu kolejna wiadomość wczytuje całą historię sesji od nowa, po pełnej cenie.">
          <input type="checkbox" checked={!!cfg.autoCompactCache} onChange={(e) => setCfg({ autoCompactCache: e.target.checked })} />
          {' '}Auto-kompakt orkiestratora 5 min przed wygaśnięciem cache (1 h bezczynności)
        </label>
        <div className="muted">
          Gdy orkiestrator nic nie robi, a jego sesja ma co najmniej 30 tys. tokenów, na 5 min przed wygaśnięciem cache zapisuje notatki
          do docs/ORCHESTRATOR_NOTES.md (jeszcze tanio) i sesja jest zamykana. Kolejna wiadomość startuje małą, świeżą sesję zamiast
          wczytywać całą historię od nowa. Odliczanie widać w panelu bocznym pod limitami.
          {' '}Kompakt następuje też wcześniej, ok. 4 min przed uśpieniem komputera przez Windows (uśpiony komputer by go nie wykonał)
          {data.sleepAfterSec > 0 ? ` – ten komputer usypia się teraz po ${Math.round(data.sleepAfterSec / 60)} min bez ruchu myszy i klawiatury.` : ' – usypianie jest teraz wyłączone.'}
        </div>
      </section>

      <section className="panel">
        <h3>💤 Zasilanie</h3>
        <label className="check"><input type="checkbox" checked={!!cfg.keepAwake} onChange={(e) => setCfg({ keepAwake: e.target.checked })} /> Nie usypiaj komputera, gdy agenci pracują</label>
        <label className="check"><input type="checkbox" disabled={!cfg.keepAwake || data.modernStandby} checked={!!cfg.keepDisplayOn || (!!cfg.keepAwake && data.modernStandby)} onChange={(e) => setCfg({ keepDisplayOn: e.target.checked })} /> Nie wygaszaj też ekranu</label>
        {data.modernStandby && cfg.keepAwake && (
          <div className="notice">
            Ten komputer używa trybu Modern Standby – Windows usypia go razem z wygaszeniem ekranu. Dlatego w czasie pracy agentów
            ekran zostaje włączony (inaczej komputer i tak by zasnął). Zablokowanie komputera (Win+L) nie przeszkadza agentom.
          </div>
        )}
        <div className="muted">
          Blokada działa tylko w czasie pracy agentów. Gdy praca stanie (limit użycia, „Wstrzymaj”, „Wstrzymaj po zadaniu” po dokończeniu zadań,
          koniec zadań albo czekanie na Twoją odpowiedź), komputer znowu usypia się według ustawień Windows.
          Jeśli zaśnie w czasie oczekiwania na limit, praca ruszy po wybudzeniu.
        </div>
      </section>

      <AlertsSection alerts={cfg.usageAlerts || []} onChange={(usageAlerts) => setCfg({ usageAlerts })} />

      <section className="panel">
        <h3>🔁 Przebieg zadania</h3>
        <div className="pipeline-preview">
          <span className="chip on">Developer</span> →
          <span className={cfg.reviewerEnabled ? 'chip on' : 'chip off'}>Code review</span> →
          <span className={cfg.testerEnabled ? 'chip on' : 'chip off'}>Tester</span> →
          <span className="chip">✔ commit</span>
        </div>
        <label className="check"><input type="checkbox" checked={cfg.reviewerEnabled} onChange={(e) => setCfg({ reviewerEnabled: e.target.checked })} /> Code review po developerze</label>
        <label className="check"><input type="checkbox" checked={cfg.testerEnabled} onChange={(e) => setCfg({ testerEnabled: e.target.checked })} /> Testy po developerze</label>
        <Field label="Maks. nieudanych prób zadania" hint="potem zadanie trafia do orkiestratora (ponów / zapytaj Cię / pomiń)">
          <input type="number" min={1} value={cfg.maxAttempts} onChange={(e) => setCfg({ maxAttempts: parseInt(e.target.value) || 3 })} />
        </Field>
      </section>

      <StandardsSection text={data.prompts.standards} onChange={(t) => setPrompt('standards', t)} onReset={() => reset('standards')} />

      <section className="panel">
        <h3>🤖 Agenci</h3>
        <div className="role-cards">
          {data.roles.map((r) => (
            <RoleCard key={r} role={r} cfg={cfg.roles[r]} prompt={data.prompts[r]}
              onCfg={(patch) => setRoleCfg(r, patch)} onPrompt={(t) => setPrompt(r, t)} onReset={() => reset(r)} />
          ))}
        </div>
      </section>

      <div className="save-bar">
        <button className="primary" disabled={!dirty} onClick={save}>Zapisz ustawienia</button>
        {dirty ? <span className="muted">Masz niezapisane zmiany.</span> : msg && <span className="muted">{msg}</span>}
      </div>
    </div>
  )
}
