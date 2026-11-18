import React, { useEffect, useState } from 'react'
import { api, ROLES } from './api.js'
import { Field, Section, Info } from './SettingsUI.jsx'
import { RoleCard, rolesSummary } from './SettingsAgents.jsx'
import AlertsFields from './SettingsAlerts.jsx'
import WakeFields from './SettingsWake.jsx'

const PERMISSION_MODES = [
  ['full', 'Pełny', 'Agenci działają z flagą --dangerously-skip-permissions: w pełni autonomicznie, bez akceptacji żadnych poleceń.'],
  ['auto', 'Auto (bezpieczniejszy)', 'Klasyfikator przepuszcza zwykłą pracę w projekcie (edycja, testy, instalacja zależności, lokalny git), a blokuje ryzykowne polecenia: usuwanie poza projektem, wysyłanie danych na zewnątrz, git push, zmiany w systemie. Zablokowana akcja zatrzymuje zadanie z pytaniem do Ciebie.'],
]

const SEND_KEYS = [
  ['ctrl', 'Ctrl+Enter wysyła', 'Enter wstawia nową linię – wygodne przy dłuższych wiadomościach.'],
  ['enter', 'Enter wysyła', 'Nową linię wstawisz przez Shift+Enter.'],
]

const yes = (b) => (b ? '✓' : '✗')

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

  const perm = cfg.permissionMode === 'auto' ? 'auto' : 'full'
  const alerts = cfg.usageAlerts || []
  const stdOn = (data.prompts.standards || '').trim() !== ''

  return (
    <div className="settings">
      <h2>Ustawienia</h2>

      <Section id="security" icon="🛡" title="Bezpieczeństwo"
        summary={`Uprawnienia agentów: ${PERMISSION_MODES.find(([k]) => k === perm)[1]}`}>
        <div className="radio-list">
          {PERMISSION_MODES.map(([k, label, desc]) => (
            <label key={k} className="radio-card">
              <input type="radio" name="permissionMode" checked={perm === k} onChange={() => setCfg({ permissionMode: k })} />
              <span><b>{label}</b><br /><small className="muted">{desc}</small></span>
            </label>
          ))}
        </div>
        <Info>
          Zmiana działa od następnego uruchomienia agenta – zadania w toku kończą się w starym trybie. W trybie Auto agent nie obchodzi
          blokady: kończy zadanie jako „blocked” i opisuje, co chciał zrobić i po co. Jeśli się zgadzasz, odpowiedz z inną drogą
          albo wykonaj to sam – ponowione zadanie nadal działa w trybie Auto. Ocena poleceń kosztuje trochę tokenów i czasu.
        </Info>
      </Section>

      <Section id="pipeline" icon="🔁" title="Przebieg zadania"
        summary={`review ${yes(cfg.reviewerEnabled)} · testy ${yes(cfg.testerEnabled)} · maks. ${cfg.maxAttempts} prób`}>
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
      </Section>

      <Section id="agents" icon="🤖" title="Agenci" summary={rolesSummary(data.roles, cfg.roles)}>
        <div className="role-cards">
          {data.roles.map((r) => (
            <RoleCard key={r} role={r} cfg={cfg.roles[r]} prompt={data.prompts[r]}
              onCfg={(patch) => setRoleCfg(r, patch)} onPrompt={(t) => setPrompt(r, t)} onReset={() => reset(r)} />
          ))}
        </div>
      </Section>

      <Section id="standards" icon="📐" title="Standard projektu"
        summary={stdOn ? 'włączony – dokumentacja, struktura kodu, przenośność' : 'wyłączony'}>
        <p className="muted small">Wspólne zasady dla każdego projektu, dołączane do promptu każdej roli. Pusty = wyłączony.</p>
        <div className="row"><button onClick={() => reset('standards')}>Przywróć domyślny</button></div>
        <textarea className="doc-edit" value={data.prompts.standards || ''} onChange={(e) => setPrompt('standards', e.target.value)} />
      </Section>

      <Section id="tokens" icon="💰" title="Limity i oszczędzanie tokenów"
        summary={`stop przy ${cfg.usageStopPercent}% limitu 5 h · kontekst orkiestratora ${Math.round(cfg.orchContextLimit / 1000)}k · auto-kompakt ${yes(cfg.autoCompactCache)}`}>
        <Field label="Zatrzymaj przy zużyciu limitu 5 h (%)" hint="wznowienie automatycznie po odnowieniu; 100 = wyłączone">
          <input type="number" min={10} max={100} step={5} value={cfg.usageStopPercent} onChange={(e) => setCfg({ usageStopPercent: parseFloat(e.target.value) || 90 })} />
        </Field>
        <Field label="Limit kontekstu orkiestratora (tokeny)" hint="po przekroczeniu zapisuje notatki i zaczyna nową sesję">
          <input type="number" min={20000} step={10000} value={cfg.orchContextLimit} onChange={(e) => setCfg({ orchContextLimit: parseInt(e.target.value) || 120000 })} />
        </Field>
        <label className="check">
          <input type="checkbox" checked={!!cfg.autoCompactCache} onChange={(e) => setCfg({ autoCompactCache: e.target.checked })} />
          {' '}Auto-kompakt orkiestratora 5 min przed wygaśnięciem cache (1 h bezczynności)
        </label>
        <Info>
          Cache promptu żyje 1 h od ostatniego wywołania orkiestratora. Gdy orkiestrator nic nie robi, a jego sesja ma co najmniej 30 tys. tokenów,
          na 5 min przed wygaśnięciem cache zapisuje notatki do docs/ORCHESTRATOR_NOTES.md (jeszcze tanio) i sesja jest zamykana. Kolejna
          wiadomość startuje małą, świeżą sesję zamiast wczytywać całą historię od nowa. Odliczanie widać w panelu bocznym pod limitami.
          {' '}Kompakt następuje też ok. 4 min przed uśpieniem komputera przez Windows
          {data.sleepAfterSec > 0 ? ` – ten komputer usypia się po ${Math.round(data.sleepAfterSec / 60)} min bez ruchu myszy i klawiatury.` : ' – usypianie jest teraz wyłączone.'}
        </Info>
      </Section>

      <Section id="alerts" icon="🔔" title="Powiadomienia o limicie 5 h"
        summary={alerts.length ? `progi: ${alerts.map((a) => a.percent + '%').join(', ')}` : 'wyłączone'}>
        <AlertsFields alerts={alerts} onChange={(usageAlerts) => setCfg({ usageAlerts })} />
      </Section>

      <Section id="power" icon="💤" title="Zasilanie"
        summary={[
          cfg.keepAwake ? `nie usypiaj w czasie pracy${cfg.keepDisplayOn || data.modernStandby ? ' · ekran włączony' : ''}` : 'usypianie według Windows',
          cfg.wakeAfterLimit ? 'budzik po limicie ✓' : '',
        ].filter(Boolean).join(' · ')}>
        <label className="check"><input type="checkbox" checked={!!cfg.keepAwake} onChange={(e) => setCfg({ keepAwake: e.target.checked })} /> Nie usypiaj komputera, gdy agenci pracują</label>
        <label className="check"><input type="checkbox" disabled={!cfg.keepAwake || data.modernStandby} checked={!!cfg.keepDisplayOn || (!!cfg.keepAwake && data.modernStandby)} onChange={(e) => setCfg({ keepDisplayOn: e.target.checked })} /> Nie wygaszaj też ekranu</label>
        {data.modernStandby && cfg.keepAwake && (
          <div className="notice">
            Ten komputer używa trybu Modern Standby – Windows usypia go razem z wygaszeniem ekranu, więc w czasie pracy agentów
            ekran zostaje włączony. Zablokowanie komputera (Win+L) nie przeszkadza agentom.
          </div>
        )}
        <Info>
          Blokada działa tylko w czasie pracy agentów. Gdy praca stanie (limit użycia, „Wstrzymaj”, koniec zadań albo czekanie na Twoją
          odpowiedź), komputer znowu usypia się według ustawień Windows. Jeśli zaśnie w czasie oczekiwania na limit, praca ruszy po wybudzeniu.
        </Info>
        <hr className="sep" />
        <WakeFields enabled={cfg.wakeAfterLimit} initial={data.wake} onChange={(wakeAfterLimit) => setCfg({ wakeAfterLimit })} />
      </Section>

      <Section id="chat" icon="💬" title="Czat"
        summary={`wysyłanie: ${cfg.chatSendKey === 'enter' ? 'Enter' : 'Ctrl+Enter'}`}>
        <div className="radio-list">
          {SEND_KEYS.map(([k, label, desc]) => (
            <label key={k} className="radio-card">
              <input type="radio" name="chatSendKey" checked={(cfg.chatSendKey === 'enter' ? 'enter' : 'ctrl') === k} onChange={() => setCfg({ chatSendKey: k })} />
              <span><b>{label}</b><br /><small className="muted">{desc}</small></span>
            </label>
          ))}
        </div>
      </Section>

      <Section id="general" icon="⚙" title="Zaawansowane" summary={`Claude CLI: ${cfg.claudePath || 'claude'}`}>
        <Field label="Ścieżka do Claude CLI">
          <input value={cfg.claudePath} onChange={(e) => setCfg({ claudePath: e.target.value })} />
        </Field>
      </Section>

      <div className="save-bar">
        <button className="primary" disabled={!dirty} onClick={save}>Zapisz ustawienia</button>
        {dirty ? <span className="muted">Masz niezapisane zmiany.</span> : msg && <span className="muted">{msg}</span>}
      </div>
    </div>
  )
}
