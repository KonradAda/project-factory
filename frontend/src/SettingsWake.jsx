import React, { useEffect, useState } from 'react'
import { api } from './api.js'
import { Info } from './SettingsUI.jsx'

const hhmm = (unix) => new Date(unix * 1000).toLocaleTimeString('pl-PL', { hour: '2-digit', minute: '2-digit' })

// Budzik po limicie: przełącznik, stan czasomierzy wznawiania w Windows i test "obudź za 3 min".
export default function WakeFields({ enabled, onChange, initial }) {
  const [st, setSt] = useState(initial)
  const [err, setErr] = useState('')
  // odświeżanie stanu – po teście widać, czy budzik zadziałał
  useEffect(() => {
    const t = setInterval(() => api.wakeStatus().then(setSt).catch(() => {}), 15000)
    return () => clearInterval(t)
  }, [])
  if (!st?.supported) return <div className="muted small">Budzik działa tylko na Windows.</div>

  const test = async () => {
    setErr('')
    try { setSt(await api.wakeTest()) } catch (e) { setErr(e.message) }
  }
  return (
    <div className="wake">
      <label className="check">
        <input type="checkbox" checked={!!enabled} onChange={(e) => onChange(e.target.checked)} />
        {' '}Budź komputer 2 min po odnowieniu limitu (ze snu i z hibernacji)
      </label>
      <div className="small">
        Czasomierze wznawiania w Windows: na zasilaczu {st.allowedAC ? '✅ włączone' : '⛔ wyłączone'},
        {' '}na baterii {st.allowedDC ? '✅ włączone' : '⛔ wyłączone'}
        {enabled && !st.allowedAC && <span className="warn-text"> – na zasilaczu budzik nie zadziała, włącz je w opcjach zasilania.</span>}
      </div>
      <div className="row">
        <button type="button" onClick={test} title="Ustawia budzik za 3 minuty – uśpij komputer albo zamknij pokrywę i sprawdź, czy wstanie sam">🧪 Test: obudź za 3 min</button>
        <span className="muted small">
          {st.scheduled ? `Budzik ustawiony na ${hhmm(st.scheduled)}.` : 'Brak ustawionego budzika.'}
          {st.lastFired ? ` Ostatnie wybudzenie: ${hhmm(st.lastFired)}${st.lastTest ? ' (test)' : ''}.` : ''}
        </span>
      </div>
      {err && <div className="error">{err}</div>}
      <Info>
        Gdy projekt czeka na odnowienie limitu, Fabryka ustawia systemowy budzik na 2 min po odnowieniu. Komputer może w tym czasie
        zasnąć, przejść w hibernację albo mieć zamkniętą pokrywę – Windows sam go wybudzi, a Fabryka wznowi pracę i nie pozwoli mu
        zasnąć, dopóki agenci pracują. Warunki: Fabryka uruchomiona, komputer uśpiony (nie wyłączony), czasomierze wznawiania włączone
        dla bieżącego zasilania. Test: kliknij przycisk, uśpij komputer i po ok. 4 min sprawdź tutaj „Ostatnie wybudzenie”.
      </Info>
    </div>
  )
}
