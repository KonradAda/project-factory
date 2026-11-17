import React, { useState } from 'react'
import { SOUNDS, playSound, showNotification, notifyPermission, requestNotify } from './alerts.js'
import { Info } from './SettingsUI.jsx'

// Progi powiadomień o zużyciu limitu 5 h (treść sekcji – nagłówek daje Settings).
export default function AlertsFields({ alerts, onChange }) {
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
    <>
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
        {perm === 'denied' && <span className="muted small">⚠ Okienka zablokowane w przeglądarce – odblokuj je przy adresie strony (ikona kłódki → Powiadomienia).</span>}
        {perm === 'unsupported' && <span className="muted small">Przeglądarka nie obsługuje okienek systemowych.</span>}
      </div>
      <Info>
        Po przekroczeniu progu: dźwięk + okienko Windows + komunikat w Fabryce (znika po 10 s). Każdy próg odzywa się raz na okno 5 h.
        Działa, gdy karta Fabryki jest otwarta w przeglądarce (może być w tle / zminimalizowana).
      </Info>
    </>
  )
}
