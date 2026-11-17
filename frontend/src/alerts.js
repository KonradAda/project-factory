// Powiadomienia o progach limitu 5h: dźwięk (Web Audio, bez plików) + okienko systemowe (Notification API).

export const SOUNDS = {
  chime: 'Dzwonek (delikatny)',
  gong: 'Gong (dwa tony)',
  alarm: 'Alarm (pilny)',
  none: 'Bez dźwięku',
}

let ctx = null
function audio() {
  if (!ctx) ctx = new (window.AudioContext || window.webkitAudioContext)()
  if (ctx.state === 'suspended') ctx.resume()
  return ctx
}

// Przeglądarka pozwala grać dźwięk dopiero po interakcji użytkownika – "odblokuj" audio przy pierwszym kliknięciu.
export function unlockAudioOnFirstClick() {
  const h = () => { try { audio() } catch { /* brak audio */ } window.removeEventListener('pointerdown', h) }
  window.addEventListener('pointerdown', h)
}

function tone(c, freq, start, dur, { type = 'sine', vol = 0.25 } = {}) {
  const o = c.createOscillator()
  const g = c.createGain()
  o.type = type
  o.frequency.value = freq
  const t = c.currentTime + start
  g.gain.setValueAtTime(0.0001, t)
  g.gain.exponentialRampToValueAtTime(vol, t + 0.02)
  g.gain.exponentialRampToValueAtTime(0.0001, t + dur)
  o.connect(g).connect(c.destination)
  o.start(t)
  o.stop(t + dur + 0.05)
}

export function playSound(name) {
  let c
  try { c = audio() } catch { return }
  switch (name) {
    case 'chime': // dwa jasne tony w górę
      tone(c, 880, 0, 0.6)
      tone(c, 1320, 0.15, 0.8)
      break
    case 'gong': // dwa niskie, długie tony w dół
      tone(c, 523, 0, 1.2, { vol: 0.3 })
      tone(c, 392, 0.45, 1.6, { vol: 0.3 })
      break
    case 'alarm': // trzy serie krótkich pisków
      for (let i = 0; i < 3; i++) {
        tone(c, 1000, i * 0.5, 0.15, { type: 'square', vol: 0.12 })
        tone(c, 1000, i * 0.5 + 0.2, 0.15, { type: 'square', vol: 0.12 })
      }
      break
    default:
  }
}

export function notifySupported() { return typeof Notification !== 'undefined' }
export function notifyPermission() { return notifySupported() ? Notification.permission : 'unsupported' }
export async function requestNotify() { return notifySupported() ? Notification.requestPermission() : 'unsupported' }

export function showNotification(title, body) {
  if (notifyPermission() !== 'granted') return
  try {
    const n = new Notification(title, { body, silent: true, tag: 'fabryka-usage' })
    n.onclick = () => { window.focus(); n.close() }
    setTimeout(() => n.close(), 10000)
  } catch { /* np. brak wsparcia */ }
}

// checkUsageAlerts – odpala progi przekroczone w bieżącym oknie 5h (każdy raz na okno). Zwraca odpalone progi.
const KEY = 'fabryka.usageAlertsFired'
export function checkUsageAlerts(data) {
  const w = data?.usage?.windows?.five_hour
  const alerts = data?.alerts || []
  if (!w || !w.resetsAt || w.resetsAt * 1000 < Date.now() || alerts.length === 0) return []
  const pct = w.utilization * 100
  let fired = { window: 0, percents: [] }
  try { fired = JSON.parse(localStorage.getItem(KEY)) || fired } catch { /* brak storage */ }
  if (fired.window !== w.resetsAt) fired = { window: w.resetsAt, percents: [] }
  const hit = alerts.filter((a) => pct >= a.percent && !fired.percents.includes(a.percent))
  if (hit.length === 0) return []
  // przy kilku progach naraz – jeden dźwięk/okienko dla najwyższego
  const top = hit[hit.length - 1]
  fired.percents.push(...hit.map((a) => a.percent))
  try { localStorage.setItem(KEY, JSON.stringify(fired)) } catch { /* brak storage */ }
  const reset = new Date(w.resetsAt * 1000).toLocaleTimeString('pl-PL', { hour: '2-digit', minute: '2-digit' })
  const text = `Zużyto ${Math.round(pct)}% limitu 5 h (próg ${top.percent}%). Odnowienie o ${reset}.`
  playSound(top.sound)
  showNotification('Fabryka Projektów – limit Claude', text)
  return [{ ...top, text }]
}
