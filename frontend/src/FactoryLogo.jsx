import React from 'react'

// Logo w panelu bocznym: gdy agenci pracują – dym z komina i świecące okna, gdy nie – uśpiona fabryka (z z z).
export default function FactoryLogo({ working, size = 30 }) {
  return (
    <svg className={working ? 'factory-logo working' : 'factory-logo idle'} width={size} height={size} viewBox="0 0 40 40" aria-hidden="true">
      {/* dym */}
      <g className="smoke">
        <circle cx="31" cy="9" r="2.6" />
        <circle cx="31" cy="9" r="2.6" />
        <circle cx="31" cy="9" r="2.6" />
      </g>
      {/* sen */}
      <g className="zzz">
        <text x="22" y="12">z</text>
        <text x="22" y="12">z</text>
      </g>
      {/* komin */}
      <rect className="body" x="28" y="11" width="6" height="18" rx="1" />
      {/* hala z dachem typu "piła" */}
      <path className="body" d="M4 36 V20 L12 15 V20 L20 15 V20 L28 15 V36 Z" />
      <rect className="body" x="4" y="28" width="32" height="8" rx="1" />
      {/* okna */}
      <rect className="win w1" x="7" y="23" width="4" height="4" rx=".6" />
      <rect className="win w2" x="14" y="23" width="4" height="4" rx=".6" />
      <rect className="win w3" x="21" y="23" width="4" height="4" rx=".6" />
      <rect className="door" x="16" y="30" width="6" height="6" rx=".6" />
    </svg>
  )
}
